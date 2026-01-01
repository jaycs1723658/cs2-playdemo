# dem — Build Plan

## Architecture Strategy

**Development:**
- macOS: Go server + frontend (your laptop)
- Proxmox VM: CS2 + FFmpeg + GPU streaming (192.168.1.203)
- Same Go binary runs on both, communicates over LAN

**Production:**
- AWS g4dn.xlarge: Full stack (future deployment)

No mock streaming needed — test with real CS2 on Proxmox from day one.

---

## Chunk 1: Project Skeleton

**Goal:** Basic Go server that responds to HTTP requests.

```
dem/
├── go.mod
├── main.go
├── web/
│   └── index.html
└── plan.md
```

**Tasks:**
- Initialize Go module
- HTTP server on port 3000
- Serve static HTML at `/`
- Health check at `/health`
- Verify: `curl localhost:3000/health`

---

## Chunk 2: Demo File Handling

**Goal:** Download and parse demo files locally.

**Tasks:**
- `POST /api/session` accepts `{"demoUrl": "..."}`
- Download demo to `/tmp/demos/`
- Parse with `demoinfocs-golang` library
- Extract: map, duration, tickrate, players, rounds
- Return metadata JSON
- Verify: Upload test demo, get metadata back

**Dev note:** This works identically on macOS and Proxmox VM.

---

## Chunk 3: Frontend Shell

**Goal:** UI that can display demo metadata.

**Tasks:**
- Landing page with URL input form
- POST to `/api/session` on submit
- Display metadata (map, players, rounds)
- Basic styling (dark theme from plan)
- No video yet, just data display
- Verify: Load demo URL, see metadata appear

---

## Chunk 4: WebRTC Server

**Goal:** Implement Pion WebRTC endpoint.

**Tasks:**
- Add Pion dependencies
- `POST /webrtc` accepts SDP offer, returns answer
- Create video/audio tracks
- RTP listener on UDP ports
- Frontend connects to WebRTC
- Verify: Endpoint returns valid SDP (no stream yet)

---

## Chunk 5: Proxmox VM Setup

**Goal:** Provision Ubuntu VM with GPU passthrough.

**Tasks:**
- Create Ubuntu 22.04 VM on Proxmox
- Pass through one NVIDIA A2/A16 GPU
- Install: nvidia-drivers, xvfb, ffmpeg, pulseaudio
- Install SteamCMD + CS2
- Create `start.sh` to launch Xvfb + PulseAudio
- Verify: `nvidia-smi` shows GPU, CS2 binary exists

**VM specs:** 8GB RAM, 4 vCPU, 100GB disk, bridged network

---

## Chunk 6: CS2 Integration

**Goal:** Launch CS2 with demo on Proxmox VM.

**Tasks:**
- SSH demo file from macOS to Proxmox VM
- Launch CS2 with `+playdemo` command
- Connect via RCON (port 27015)
- Send test command: `demo_pause`
- Verify: CS2 running, RCON responds over LAN

---

## Chunk 7: Real Streaming Pipeline

**Goal:** Capture CS2 output, stream to browser.

**Tasks:**
- Launch FFmpeg to capture Xvfb display + PulseAudio
- Encode with NVENC (H264) + Opus
- Output RTP to localhost ports
- Pion reads RTP, sends via WebRTC
- Frontend displays CS2 demo
- Verify: See actual demo playback in browser

---

## Chunk 8: Playback Controls

**Goal:** Play, pause, seek, speed.

**Tasks:**
- WebSocket endpoint at `/ws`
- Commands: play, pause, speed, seek
- Map to RCON commands
- Frontend buttons trigger WebSocket messages
- Timeline bar clickable for seeking
- Verify: Click timeline, demo jumps to tick

---

## Chunk 9: Player POV & Camera

**Goal:** Follow players, free camera, X-ray.

**Tasks:**
- Render player list from metadata
- Click player → `spec_player` via RCON
- Free cam button → `spec_mode 3`
- X-ray toggle → `spec_show_xray`
- Keyboard shortcuts (space, arrows, X, F)
- Verify: Click player name, camera follows them

---

## Chunk 10: Session Lifecycle

**Goal:** Clean shutdown, prevent resource leaks.

**Tasks:**
- `DELETE /api/session` kills CS2, FFmpeg
- Session timeout after 10min idle
- Clean up demo files
- Handle concurrent requests gracefully (reject if active)
- Verify: End session, confirm processes killed

---

## Chunk 11: Polish

**Goal:** Handle errors, improve UX.

**Tasks:**
- Loading states during demo download
- Error messages for bad URLs, failed parsing
- Round selector dropdown
- Round markers on timeline
- Responsive layout
- Verify: Try invalid URL, see helpful error

---

## Deployment

**macOS (dev):** `go run main.go`
**Proxmox VM:** `./start.sh` then `./dem`
**AWS (future):** Same as Proxmox

---

## Testing Strategy

Manual testing only. No unit tests initially.

**Test checklist per chunk:**
- Does it run without crashing?
- Does the happy path work?
- Does one bad input break it?

Add tests later if needed.

---

## Environment Variables

```bash
# macOS
export PORT=3000
export PROXMOX_HOST=192.168.1.149

# Proxmox VM
export RCON_PASS=secret
export CS2_PATH=/opt/cs2/game/bin/linuxsteamrt64/cs2
export PORT=3000
```

---

## Dependencies

```
github.com/gorcon/rcon                      # RCON client
github.com/markus-wa/demoinfocs-golang/v4   # Demo parser
github.com/pion/webrtc/v4                   # WebRTC
github.com/pion/interceptor                 # Pion helpers
```

All work on macOS and Linux.

---

## Proxmox Advantages

- Zero AWS costs during development
- 4 GPUs available for parallel testing
- ~1ms LAN latency vs ~50ms to AWS
- Full control over VM configuration
- Faster iteration cycle

---

## Current Status

**Completed:**
- ✓ Chunk 5: Proxmox VM Setup (all dependencies + Steam)
- ✓ Chunk 1: Project Skeleton
- ✓ Chunk 2: Demo File Handling (S3 422MB demo tested)
- ✓ Chunk 3: Frontend Shell (metadata display working)
- ✓ Chunk 4: WebRTC Server (Pion fully functional)
- ✓ Chunk 6: CS2 Integration (90% - launches but Steam IPC blocked)
- ✓ Chunk 7: Streaming Pipeline (95% - FFmpeg → RTP → WebRTC working)

**Blocked:**
- CS2 cannot connect to Steam Client IPC
- WebRTC pipeline confirmed working via screenshots
- Browser receives video but shows black screen (encoding CS2 error dialog)
- See BLOCKER.md for detailed analysis and next steps

**What's Working:**
- Demo download and parsing
- WebRTC connection (ICE connected, tracks delivered)
- FFmpeg capture (proven via screenshots)
- Steam authentication (logged in successfully)

**What's Not:**
- CS2 rendering (stuck on Steam connection error)

**Proxmox VM Ready:**
- Ubuntu 22.04.5 LTS at 192.168.1.203
- CS2 Dedicated Server installed (33GB)
- FFmpeg with NVENC support
- Xvfb + PulseAudio configured
- Go 1.22.10 installed
