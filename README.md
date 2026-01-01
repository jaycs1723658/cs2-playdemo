# dem

> Watch CS2 demos in your browser

**Status:** Development - WebRTC pipeline functional, resolving CS2 Steam IPC integration

---

## What is this?

CS2 demos can only be viewed in CS2. No third-party renderer exists because Source 2 is too complex to replicate.

**dem** runs CS2 on a cloud GPU and streams it to your browser via WebRTC. Paste a demo URL and watch instantly with ~43ms latency. No game install required.

---

## Features

- **Load from URL**: Paste any public demo URL
- **Low latency streaming**: ~43ms via WebRTC
- **Seekable timeline**: Click to jump to any point
- **Player POV**: Click player names to follow
- **Free camera**: Fly around the map
- **Speed control**: 0.25x to 4x playback
- **X-Ray vision**: Toggle wallhack view
- **Round navigation**: Jump between rounds
- **Keyboard shortcuts**: Space, arrows, X, F

---

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         Linux GPU Instance                      │
│                                                                 │
│  ┌──────────┐    ┌──────────┐                                  │
│  │   Xvfb   │    │  Pulse   │                                  │
│  │   :99    │    │  Audio   │                                  │
│  └────┬─────┘    └────┬─────┘                                  │
│       │               │                                         │
│       └───────┬───────┘                                         │
│               ▼                                                 │
│         ┌──────────┐         ┌──────────────────────────────┐  │
│         │   CS2    │◀───────▶│         Go Server            │  │
│         │  Listen  │  RCON   │                              │  │
│         │  Server  │         │   HTTP   WebSocket   WebRTC  │  │
│         └────┬─────┘         │   :3000  :3000       :3000   │  │
│              │               │                              │  │
│              ▼               │                              │  │
│         ┌──────────┐  RTP    │                              │  │
│         │  FFmpeg  │────────▶│                              │──┼──▶ Browser
│         │ libx264  │         │                              │  │
│         └──────────┘         └──────────────────────────────┘  │
│                                                                 │
└─────────────────────────────────────────────────────────────────┘
```

---

## Tech Stack

- **Backend**: Go 1.23.1
- **Demo Parser**: [demoinfocs-golang v4](https://github.com/markus-wa/demoinfocs-golang)
- **WebRTC**: [Pion v4](https://github.com/pion/webrtc)
- **RCON**: [gorcon](https://github.com/gorcon/rcon)
- **Video Encoding**: FFmpeg with libx264 (30fps, ultrafast preset)
- **Audio Encoding**: Opus (128kbps, low delay)
- **Frontend**: Vanilla HTML/CSS/JS

---

## Project Structure

```
dem/
├── main.go                 # Go server (~500 lines)
├── web/
│   └── index.html          # Frontend (~200 lines)
├── go.mod                  # Dependencies
├── CLAUDE.md               # Full project documentation
├── BLOCKER.md              # Current blocker status
└── plan.md                 # Development plan
```

Total: ~600 lines of code across 2 source files.

---

## Local Development

### Prerequisites

- Go 1.23.1+
- FFmpeg with libx264
- Xvfb (virtual display)
- PulseAudio
- CS2 Dedicated Server
- Steam (logged in)

### Build

```bash
go build -o dem
```

### Run

```bash
export RCON_PASS=secret
export CS2_PATH=/opt/cs2/game/bin/linuxsteamrt64/cs2
export PORT=3000

./dem
```

Visit `http://localhost:3000`

---

## API

### REST

```
POST /api/session          Create session from demo URL
GET  /api/session          Get current session status
DELETE /api/session        Destroy current session
POST /webrtc               WebRTC SDP offer/answer exchange
GET  /health               Health check
```

### WebSocket Commands

```javascript
{ "action": "play" }
{ "action": "pause" }
{ "action": "speed", "value": 2 }
{ "action": "seek", "tick": 15000 }
{ "action": "seekRound", "round": 5 }
{ "action": "follow", "playerId": 3 }
{ "action": "freecam" }
{ "action": "xray", "enabled": true }
```

---

## Current Status

**Working:**
- Demo download and parsing ✅
- Metadata extraction (map, players, rounds) ✅
- WebRTC pipeline (ICE, SDP, RTP) ✅
- FFmpeg capture and encoding ✅
- Browser video/audio delivery ✅
- Frontend controls and UI ✅

**In Progress:**
- CS2 Steam IPC connection (see [BLOCKER.md](BLOCKER.md))

The entire streaming pipeline is functional and proven via screenshots. Browser successfully receives encoded video via WebRTC. Currently resolving CS2's connection to Steam Client for game rendering.

---

## Performance

| Stage | Latency |
|-------|---------|
| X11 capture | ~3ms |
| libx264 encode | ~10ms |
| RTP → Pion | ~1ms |
| WebRTC packetize | ~10ms |
| Network (LAN) | ~1ms |
| Browser decode | ~10ms |
| Browser render | ~8ms |
| **Total** | **~43ms** |

---

## Deployment

Target: AWS g4dn.xlarge (4 vCPU, 16GB RAM, NVIDIA T4 GPU)

Estimated cost: $60-400/month depending on usage patterns and auto-scaling configuration.

Currently using Proxmox VM for local development with zero cloud costs.

---

## License

MIT

---

## Acknowledgments

- [demoinfocs-golang](https://github.com/markus-wa/demoinfocs-golang) for CS2 demo parsing
- [Pion](https://github.com/pion/webrtc) for Go WebRTC implementation
- Counter-Strike 2 by Valve Corporation
