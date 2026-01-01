# Current Blocker: CS2 Won't Connect to Steam Client

## Status

**WebRTC Pipeline:** ✅ WORKING
- Demo download: ✅ Working (422MB S3 file)
- Demo parsing: ✅ Working (10 players, 26 rounds extracted)
- WebRTC connection: ✅ Connected (ICE connected, tracks received)
- FFmpeg capture: ✅ Working (RTP packets flowing, screenshots prove capture works)
- Video delivery: ✅ Working (browser receives video/audio tracks)

**CS2 Rendering:** ❌ BLOCKED
- CS2 launches but shows error: "Failed to connect with local Steam Client process"
- Error appears even though Steam is running and logged in
- Screenshots show CS2 error dialog being captured
- Browser shows black screen (receiving encoded black pixels from error screen)

## What Works

```
✅ Demo URL → Download (422MB)
✅ Demo file → Parser → Metadata (map, players, rounds, ticks)
✅ Xvfb :99 → 1280x960 virtual display
✅ PulseAudio → game sink configured
✅ Steam → Installed, logged in (snakedaddy6), 23 processes running
✅ CS2 binary → Launches successfully
✅ FFmpeg → Captures Xvfb + PulseAudio
✅ H.264 software encoding (libx264)
✅ RTP → UDP packets to localhost:5004 (video) and :5006 (audio)
✅ Go RTP listeners → Receiving packets (tested with tcpdump)
✅ Pion WebRTC → Server creates peer connection
✅ Browser → ICE connected, tracks received, video element has srcObject
```

## What's Broken

```
❌ CS2 → Steam IPC connection
   Error: "Failed to connect with local Steam Client process"
   Error: "VConComm failed to listen on port 29000 with 1 connections"
```

## Evidence

**Screenshots prove capture works:**
- `/tmp/screenshot*.png` shows CS2 error dialogs being rendered
- FFmpeg is capturing these dialogs
- RTP packets are flowing (50,000+ video packets logged)
- WebRTC receives and decodes them

**Browser console shows pipeline works:**
```
Created offer, sending to server
ICE connection state: checking
Received track: video dem-video
Video element srcObject set
Received track: audio dem-audio
Video element srcObject set
Video playback started
ICE connection state: connected
Connection state: connected
```

**But browser shows:** Black screen only

## Root Cause

CS2 requires **bidirectional IPC** with Steam Client to initialize rendering. The error dialog appears because:

1. CS2 launches before Steam is ready
2. CS2 tries to create IPC socket on port 29000
3. Steam Client process isn't responding to CS2's connection attempts
4. CS2 falls back to showing error dialog instead of rendering demo

The Steam Client is running but not responding to CS2's IPC requests. This could be:
- Steam not fully initialized when CS2 starts
- Steam running in wrong mode (-silent might disable IPC)
- Permission or path mismatch between Steam and CS2

## Attempted Fixes

1. ✅ Installed Steam via apt
2. ✅ Logged in with QR code (approved on mobile)
3. ✅ Added 15s delay before CS2 launch
4. ✅ Killed old CS2 processes blocking port 29000
5. ❌ CS2 still can't connect to Steam

## Next Steps to Try

1. **Launch Steam in normal mode** (not -silent)
   - Steam might need full UI initialization for IPC to work

2. **Use Steam to launch CS2** instead of direct binary
   - `steam -applaunch 730 +playdemo /path/to/demo.dem`
   - Ensures proper parent-child process relationship

3. **Wait for Steam UI to fully load** before launching CS2
   - Add longer delay or poll for Steam readiness

4. **Check Steam logs** for IPC initialization
   - `~/.steam/steam/logs/*.txt`

5. **Alternative: Skip Steam entirely**
   - Use CS:GO (app 740) which has working dedicated server
   - Or find CS2 demo rendering without Steam requirement

## Current Architecture

```
Proxmox VM (192.168.1.203)
├─ Xvfb :99 (1280x960)
├─ PulseAudio (game sink)
├─ Steam (logged in, 23 processes)
├─ CS2 (launches, stuck on Steam error)
├─ FFmpeg (capturing error screen, encoding H.264)
├─ Go server (receiving RTP, serving WebRTC)
└─ Browser (WebRTC connected, black screen)
```

## Files

- **Server:** 192.168.1.203
- **Binary:** /opt/dem/dem
- **CS2:** /opt/cs2/game/bin/linuxsteamrt64/cs2
- **Steam:** /root/.steam/steam
- **Logs:** /tmp/dem.log, /tmp/steam_login.log, /tmp/cs2_*.log

## Time Investment

- Server setup: Complete
- Demo parsing: Complete
- WebRTC pipeline: Complete
- **Blocked on:** CS2 ↔ Steam IPC connection
