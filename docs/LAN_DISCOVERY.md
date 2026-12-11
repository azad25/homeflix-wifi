# Finding the server on the home network

HomeFlix TV finds the server by itself, so nobody has to type an IP address.

## How it works

1. The TV app broadcasts the text `HOMEFLIX_DISCOVER_V1` to UDP port **8253**.
2. Every HomeFlix server on the network answers the sender with JSON:

   ```json
   {"service":"homeflix","name":"living-room-pc","port":8252,"api_path":"/api"}
   ```

3. The app builds the address from the reply's source IP plus `port` and
   `api_path` (for example `http://192.168.0.109:8252/api`), checks that it
   answers, and saves it as the server address.

The app looks when it starts and the saved server doesn't answer, and when
you choose **Settings → Find server automatically**. Typing an address in
**Settings → Server address** still works and always wins until the next time
that address stops answering.

The server only answers probes from private, loopback and link-local
addresses, so it can't be used to bounce traffic at addresses on the internet.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `HOMEFLIX_DISCOVERY` | on | `off` stops the server answering |
| `HOMEFLIX_DISCOVERY_PORT` | `8253` | UDP port to listen on (the TV app uses 8253) |
| `HOMEFLIX_SERVER_NAME` | hostname | Name shown when more than one server answers |

## Firewalls and Docker

- Allow inbound UDP 8253 on the server, e.g. `sudo ufw allow 8253/udp`.
- Broadcasts don't cross Docker's default bridge network. Run the backend
  container with `network_mode: host`, or set the address on the TV by hand.
- The TV and the server have to be on the same network segment; most routers
  don't pass broadcasts between a guest Wi-Fi and the main network.

## Code

- Server: `backend/internal/services/discovery` (standard library only, tested
  over loopback).
- TV app: `util/ServerDiscovery.kt` in homeflix-tv-app.
