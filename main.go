package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/gorcon/rcon"
	dem "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/events"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/intervalpli"
	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"
)

//go:embed web/index.html
var webFS embed.FS

var (
	videoTrack *webrtc.TrackLocalStaticRTP
	audioTrack *webrtc.TrackLocalStaticRTP
	session    *Session
	sessionMu  sync.RWMutex
	rconPass = getEnv("RCON_PASS", "secret")
	cs2Path  = getEnv("CS2_PATH", "/opt/cs2/game/bin/linuxsteamrt64/cs2")
)

type Session struct {
	ID       string
	Metadata *Metadata
	demoPath string
	cs2      *exec.Cmd
	cs2Log   *os.File
	ffmpeg   *exec.Cmd
	rcon     *rcon.Conn
	cancel   context.CancelFunc
}

type Metadata struct {
	Map        string   `json:"map"`
	Duration   float64  `json:"duration"`
	TickRate   float64  `json:"tickRate"`
	TotalTicks int      `json:"totalTicks"`
	Players    []Player `json:"players"`
	Rounds     []Round  `json:"rounds"`
}

type Player struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	SteamID string `json:"steamId"`
	Team    string `json:"team"`
}

type Round struct {
	Number int     `json:"number"`
	Tick   int     `json:"tick"`
	Time   float64 `json:"time"`
}

type Command struct {
	Action   string  `json:"action"`
	Value    float64 `json:"value,omitempty"`
	Tick     int     `json:"tick,omitempty"`
	Seconds  float64 `json:"seconds,omitempty"`
	Round    int     `json:"round,omitempty"`
	PlayerID int     `json:"playerId,omitempty"`
	Enabled  bool    `json:"enabled,omitempty"`
}

func main() {
	port := getEnv("PORT", "3000")
	os.MkdirAll("/tmp/demos", 0755)

	var err error
	videoTrack, err = webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeH264,
			ClockRate: 90000,
		},
		"video", "dem-video",
	)
	if err != nil {
		log.Fatal(err)
	}

	audioTrack, err = webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeOpus,
			ClockRate: 48000,
			Channels:  2,
		},
		"audio", "dem-audio",
	)
	if err != nil {
		log.Fatal(err)
	}

	go rtpListener("127.0.0.1:5004", videoTrack)
	go rtpListener("127.0.0.1:5006", audioTrack)

	http.HandleFunc("/", serveIndex)
	http.HandleFunc("/health", handleHealth)
	http.HandleFunc("/api/session", handleSession)
	http.Handle("/ws", websocket.Handler(handleWebSocket))
	http.HandleFunc("/webrtc", handleWebRTC)

	log.Printf("dem server starting on port %s", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}

func serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html")
	w.Write(data)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

func handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.Method {
	case "POST":
		sessionMu.Lock()
		defer sessionMu.Unlock()

		if session != nil {
			http.Error(w, `{"error":"session already active"}`, http.StatusConflict)
			return
		}

		var req struct {
			DemoURL string `json:"demoUrl"`
		}

		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
			return
		}

		if req.DemoURL == "" {
			http.Error(w, `{"error":"demoUrl required"}`, http.StatusBadRequest)
			return
		}

		sess, err := createSession(req.DemoURL)
		if err != nil {
			log.Printf("Session creation failed: %v", err)
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), http.StatusInternalServerError)
			return
		}

		session = sess

		json.NewEncoder(w).Encode(map[string]interface{}{
			"sessionId": sess.ID,
			"metadata":  sess.Metadata,
		})

	case "DELETE":
		destroySession()
		json.NewEncoder(w).Encode(map[string]bool{"success": true})

	case "GET":
		sessionMu.RLock()
		defer sessionMu.RUnlock()

		if session == nil {
			json.NewEncoder(w).Encode(map[string]bool{"active": false})
			return
		}

		json.NewEncoder(w).Encode(map[string]interface{}{
			"active":    true,
			"sessionId": session.ID,
			"metadata":  session.Metadata,
		})

	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func handleWebSocket(ws *websocket.Conn) {
	defer ws.Close()

	for {
		var cmd Command
		if err := websocket.JSON.Receive(ws, &cmd); err != nil {
			if err != io.EOF {
				log.Printf("WebSocket error: %v", err)
			}
			return
		}

		sessionMu.RLock()
		if session != nil && session.rcon != nil {
			handleCommand(session, cmd)
		}
		sessionMu.RUnlock()
	}
}

func downloadDemo(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return "", fmt.Errorf("http %d", resp.StatusCode)
	}

	filename := fmt.Sprintf("%d.dem", time.Now().UnixNano())
	demoPath := filepath.Join("/tmp/demos", filename)

	f, err := os.Create(demoPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	n, err := io.Copy(f, resp.Body)
	if err != nil {
		return "", err
	}

	log.Printf("Downloaded %.1fMB to %s", float64(n)/1024/1024, demoPath)
	return demoPath, nil
}

func parseDemo(path string) (*Metadata, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	p := dem.NewParser(f)
	defer p.Close()

	header, err := p.ParseHeader()
	if err != nil {
		return nil, err
	}

	playersMap := make(map[uint64]*Player)
	var rounds []Round
	roundNum := 0

	p.RegisterEventHandler(func(e events.RoundStart) {
		roundNum++
		rounds = append(rounds, Round{
			Number: roundNum,
			Tick:   p.GameState().IngameTick(),
			Time:   p.CurrentTime().Seconds(),
		})
	})

	err = p.ParseToEnd()
	if err != nil {
		return nil, err
	}

	gameState := p.GameState()
	for _, participant := range gameState.Participants().All() {
		if participant.SteamID64 != 0 && (participant.Team == common.TeamCounterTerrorists || participant.Team == common.TeamTerrorists) {
			team := "CT"
			if participant.Team == common.TeamTerrorists {
				team = "T"
			}
			playersMap[participant.SteamID64] = &Player{
				ID:      participant.UserID,
				Name:    participant.Name,
				SteamID: fmt.Sprintf("%d", participant.SteamID64),
				Team:    team,
			}
		}
	}

	var players []Player
	for _, player := range playersMap {
		players = append(players, *player)
	}

	mapName := header.MapName
	tickRate := header.FrameRate()
	duration := header.PlaybackTime.Seconds()
	totalTicks := header.PlaybackFrames

	if tickRate == 0 && len(rounds) > 1 {
		tickRate = float64(rounds[len(rounds)-1].Tick) / rounds[len(rounds)-1].Time
	}

	if totalTicks == 0 && len(rounds) > 0 {
		totalTicks = rounds[len(rounds)-1].Tick
	}

	if duration == 0 && len(rounds) > 0 {
		duration = rounds[len(rounds)-1].Time
	}

	return &Metadata{
		Map:        mapName,
		Duration:   duration,
		TickRate:   tickRate,
		TotalTicks: totalTicks,
		Players:    players,
		Rounds:     rounds,
	}, nil
}

func createSession(demoURL string) (*Session, error) {
	id := fmt.Sprintf("%d", time.Now().UnixNano()%1000000)
	ctx, cancel := context.WithCancel(context.Background())

	sess := &Session{
		ID:     id,
		cancel: cancel,
	}

	log.Printf("[%s] Downloading demo: %s", id, demoURL)
	demoPath, err := downloadDemo(demoURL)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("download failed: %w", err)
	}
	sess.demoPath = demoPath

	log.Printf("[%s] Parsing demo", id)
	metadata, err := parseDemo(demoPath)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("parse failed: %w", err)
	}
	sess.Metadata = metadata

	log.Printf("[%s] Map: %s, Duration: %.0fs, Players: %d, Rounds: %d",
		id, metadata.Map, metadata.Duration, len(metadata.Players), len(metadata.Rounds))

	log.Printf("[%s] Launching CS2 as listen server", id)
	sess.cs2 = exec.CommandContext(ctx, cs2Path,
		"-insecure",
		"-novid",
		"-console",
		"-condebug",
		"-usercon",
		"-width", "1280",
		"-height", "960",
		"+ip", "127.0.1.1",
		"+sv_lan", "1",
		"+sv_cheats", "1",
		"+map", "de_dust2",
		"+rcon_password", rconPass,
		"+hostport", "27015",
		"+clientport", "27005",
	)
	sess.cs2.Env = append(os.Environ(),
		"DISPLAY=:99",
		"PULSE_SERVER=unix:/tmp/pulse/native",
		"LD_LIBRARY_PATH=/opt/cs2/game/bin/linuxsteamrt64",
	)

	sess.cs2Log, err = os.Create(fmt.Sprintf("/tmp/cs2_%s.log", id))
	if err != nil {
		log.Printf("[%s] Warning: Could not create log file: %v", id, err)
	} else {
		sess.cs2.Stdout = sess.cs2Log
		sess.cs2.Stderr = sess.cs2Log
	}

	if err := sess.cs2.Start(); err != nil {
		cancel()
		if sess.cs2Log != nil {
			sess.cs2Log.Close()
		}
		return nil, fmt.Errorf("cs2 start failed: %w", err)
	}

	log.Printf("[%s] CS2 process started with PID %d, waiting for map to load", id, sess.cs2.Process.Pid)

	go func() {
		autoClickCmd := exec.Command("/opt/auto_click_steam_dialog.sh")
		autoClickCmd.Env = append(os.Environ(), "DISPLAY=:99")
		if err := autoClickCmd.Run(); err != nil {
			log.Printf("[%s] Auto-click script error: %v", id, err)
		}
	}()

	time.Sleep(25 * time.Second)

	log.Printf("[%s] Connecting to RCON on 127.0.1.1:27015", id)
	var rconErr error
	for i := 0; i < 20; i++ {
		sess.rcon, rconErr = rcon.Dial("127.0.1.1:27015", rconPass)
		if rconErr == nil {
			log.Printf("[%s] RCON connected successfully", id)
			break
		}
		log.Printf("[%s] RCON attempt %d/20 failed: %v", id, i+1, rconErr)
		time.Sleep(3 * time.Second)
	}
	if rconErr != nil {
		cancel()
		if sess.cs2 != nil && sess.cs2.Process != nil {
			sess.cs2.Process.Kill()
		}
		if sess.cs2Log != nil {
			sess.cs2Log.Close()
		}
		return nil, fmt.Errorf("rcon connection failed after 20 attempts: %w", rconErr)
	}

	log.Printf("[%s] Loading demo via RCON: %s", id, demoPath)
	response, err := sess.rcon.Execute(fmt.Sprintf("playdemo %s", demoPath))
	if err != nil {
		log.Printf("[%s] Warning: playdemo command failed: %v", id, err)
	} else {
		log.Printf("[%s] Demo load response: %s", id, response)
	}

	log.Printf("[%s] Starting FFmpeg capture", id)
	sess.ffmpeg = exec.CommandContext(ctx, "ffmpeg",
		"-fflags", "nobuffer",
		"-flags", "low_delay",
		"-f", "x11grab",
		"-framerate", "30",
		"-video_size", "1280x960",
		"-i", ":99",
		"-f", "pulse",
		"-i", "default",
		"-map", "0:v",
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-tune", "zerolatency",
		"-profile:v", "baseline",
		"-pix_fmt", "yuv420p",
		"-b:v", "2M",
		"-maxrate", "2M",
		"-bufsize", "500k",
		"-g", "30",
		"-map", "1:a",
		"-c:a", "libopus",
		"-b:a", "128k",
		"-application", "lowdelay",
		"-f", "tee",
		"[select=v:f=rtp:ssrc=1:payload_type=96]rtp://127.0.0.1:5004|[select=a:f=rtp:ssrc=2:payload_type=111]rtp://127.0.0.1:5006",
	)
	sess.ffmpeg.Env = append(os.Environ(),
		"DISPLAY=:99",
		"PULSE_SERVER=unix:/tmp/pulse/native",
	)

	if err := sess.ffmpeg.Start(); err != nil {
		cancel()
		if sess.cs2 != nil && sess.cs2.Process != nil {
			sess.cs2.Process.Kill()
		}
		if sess.rcon != nil {
			sess.rcon.Close()
		}
		if sess.cs2Log != nil {
			sess.cs2Log.Close()
		}
		return nil, fmt.Errorf("ffmpeg start failed: %w", err)
	}

	log.Printf("[%s] Session ready", id)
	return sess, nil
}

func handleWebRTC(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	offer, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	m := &webrtc.MediaEngine{}
	m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeH264,
			ClockRate: 90000,
		},
		PayloadType: 96,
	}, webrtc.RTPCodecTypeVideo)

	m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeOpus,
			ClockRate: 48000,
			Channels:  2,
		},
		PayloadType: 111,
	}, webrtc.RTPCodecTypeAudio)

	i := &interceptor.Registry{}
	intervalPliFactory, _ := intervalpli.NewReceiverInterceptor()
	i.Add(intervalPliFactory)
	webrtc.RegisterDefaultInterceptors(m, i)

	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(m),
		webrtc.WithInterceptorRegistry(i),
	)

	pc, err := api.NewPeerConnection(webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
		},
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rtpSender, err := pc.AddTrack(videoTrack)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	go func() {
		rtcpBuf := make([]byte, 1500)
		for {
			if _, _, rtcpErr := rtpSender.Read(rtcpBuf); rtcpErr != nil {
				return
			}
		}
	}()

	rtpSender2, err := pc.AddTrack(audioTrack)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	go func() {
		rtcpBuf := make([]byte, 1500)
		for {
			if _, _, rtcpErr := rtpSender2.Read(rtcpBuf); rtcpErr != nil {
				return
			}
		}
	}()

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		log.Printf("ICE connection state: %s", state.String())
	})

	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("WebRTC connection state: %s", state.String())
	})

	err = pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  string(offer),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	gatherComplete := webrtc.GatheringCompletePromise(pc)
	err = pc.SetLocalDescription(answer)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	<-gatherComplete

	w.Header().Set("Content-Type", "application/sdp")
	w.Write([]byte(pc.LocalDescription().SDP))
}

func rtpListener(addr string, track *webrtc.TrackLocalStaticRTP) {
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		log.Printf("Failed to listen on %s: %v", addr, err)
		return
	}
	defer conn.Close()

	log.Printf("RTP listener started on %s", addr)

	buf := make([]byte, 1500)
	packetCount := 0
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("RTP read error on %s: %v", addr, err)
			}
			return
		}

		if _, err := track.Write(buf[:n]); err != nil {
			log.Printf("Failed to write RTP packet to track %s: %v", addr, err)
		}

		packetCount++
		if packetCount%1000 == 0 {
			log.Printf("RTP %s: %d packets received", addr, packetCount)
		}
	}
}

func destroySession() {
	sessionMu.Lock()
	defer sessionMu.Unlock()

	if session == nil {
		return
	}

	log.Printf("Destroying session %s", session.ID)
	session.cancel()

	if session.ffmpeg != nil && session.ffmpeg.Process != nil {
		session.ffmpeg.Process.Kill()
		session.ffmpeg.Wait()
	}
	if session.cs2 != nil && session.cs2.Process != nil {
		session.cs2.Process.Kill()
		session.cs2.Wait()
	}
	if session.rcon != nil {
		session.rcon.Close()
	}
	if session.cs2Log != nil {
		session.cs2Log.Close()
	}

	os.Remove(session.demoPath)
	session = nil
}

func handleCommand(sess *Session, cmd Command) {
	tickRate := sess.Metadata.TickRate
	if tickRate == 0 {
		tickRate = 64
	}

	var rconCmd string

	switch cmd.Action {
	case "play":
		rconCmd = "demo_resume"
	case "pause":
		rconCmd = "demo_pause"
	case "speed":
		rconCmd = fmt.Sprintf("demo_timescale %g", cmd.Value)
	case "seek":
		rconCmd = fmt.Sprintf("demo_gototick %d", cmd.Tick)
	case "seekTime":
		rconCmd = fmt.Sprintf("demo_gototick %d", int(cmd.Seconds*tickRate))
	case "seekRound":
		for _, r := range sess.Metadata.Rounds {
			if r.Number == cmd.Round {
				rconCmd = fmt.Sprintf("demo_gototick %d", r.Tick)
				break
			}
		}
	case "forward":
		rconCmd = fmt.Sprintf("demo_gototick +%d", int(tickRate*30))
	case "back":
		rconCmd = fmt.Sprintf("demo_gototick -%d", int(tickRate*30))
	case "follow":
		rconCmd = fmt.Sprintf("spec_player %d", cmd.PlayerID)
	case "freecam":
		rconCmd = "spec_mode 3"
	case "xray":
		v := 0
		if cmd.Enabled {
			v = 1
		}
		rconCmd = fmt.Sprintf("spec_show_xray %d", v)
	}

	if rconCmd != "" {
		log.Printf("[RCON] %s", rconCmd)
		if _, err := sess.rcon.Execute(rconCmd); err != nil {
			log.Printf("[RCON] Error: %v", err)
		}
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
