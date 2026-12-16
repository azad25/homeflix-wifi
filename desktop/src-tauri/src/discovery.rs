//! Finds HomeFlix servers on the home network the same way the TV app does
//! (docs/LAN_DISCOVERY.md): broadcast "HOMEFLIX_DISCOVER_V1" to UDP 8253 and
//! read the JSON replies.

use serde::{Deserialize, Serialize};
use std::net::{IpAddr, Ipv4Addr, SocketAddr, UdpSocket};
use std::time::{Duration, Instant};

pub const PROBE: &[u8] = b"HOMEFLIX_DISCOVER_V1";
pub const PORT: u16 = 8253;
/// The web app's port. The reply names the API port (8252); the window
/// loads the web app, which the server runs on 3008.
pub const WEB_PORT: u16 = 3008;

#[derive(Debug, Deserialize)]
struct Reply {
    service: String,
    #[serde(default)]
    name: String,
    #[serde(default)]
    port: u16,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
pub struct Server {
    pub name: String,
    pub host: String,
    pub api_port: u16,
    pub url: String,
}

/// Reads one reply; anything that isn't a HomeFlix answer is ignored.
pub fn parse_reply(data: &[u8], from: IpAddr) -> Option<Server> {
    let reply: Reply = serde_json::from_slice(data).ok()?;
    if reply.service != "homeflix" {
        return None;
    }
    let host = match from {
        IpAddr::V4(ip) => ip.to_string(),
        IpAddr::V6(ip) => format!("[{ip}]"),
    };
    let name = if reply.name.trim().is_empty() { host.clone() } else { reply.name.trim().to_string() };
    Some(Server {
        name,
        url: format!("http://{host}:{WEB_PORT}"),
        host,
        api_port: if reply.port == 0 { 8252 } else { reply.port },
    })
}

/// Broadcasts the probe twice and collects answers for `wait`.
/// Blocking; call it off the main thread.
pub fn discover(wait: Duration) -> Result<Vec<Server>, String> {
    let socket = UdpSocket::bind(SocketAddr::from((Ipv4Addr::UNSPECIFIED, 0)))
        .map_err(|e| format!("couldn't open a network socket: {e}"))?;
    socket.set_broadcast(true).map_err(|e| e.to_string())?;
    socket.set_read_timeout(Some(Duration::from_millis(200))).map_err(|e| e.to_string())?;

    let target = SocketAddr::from((Ipv4Addr::BROADCAST, PORT));
    socket
        .send_to(PROBE, target)
        .map_err(|e| format!("couldn't search the network: {e}"))?;

    let started = Instant::now();
    let mut resent = false;
    let mut found: Vec<Server> = Vec::new();
    let mut buf = [0u8; 2048];
    while started.elapsed() < wait {
        // A second probe in case the first was dropped (Wi-Fi often does).
        if !resent && started.elapsed() > wait / 3 {
            let _ = socket.send_to(PROBE, target);
            resent = true;
        }
        match socket.recv_from(&mut buf) {
            Ok((n, from)) => {
                if let Some(server) = parse_reply(&buf[..n], from.ip()) {
                    if !found.iter().any(|s| s.host == server.host) {
                        found.push(server);
                    }
                }
            }
            Err(_) => continue, // timeout tick
        }
    }
    found.sort_by(|a, b| a.name.to_lowercase().cmp(&b.name.to_lowercase()));
    Ok(found)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_a_server_reply() {
        let ip: IpAddr = "192.168.0.109".parse().unwrap();
        let s = parse_reply(br#"{"service":"homeflix","name":"living-room-pc","port":8252,"api_path":"/api"}"#, ip).unwrap();
        assert_eq!(s.name, "living-room-pc");
        assert_eq!(s.url, "http://192.168.0.109:3008");
        assert_eq!(s.api_port, 8252);
    }

    #[test]
    fn ignores_other_replies() {
        let ip: IpAddr = "192.168.0.2".parse().unwrap();
        assert!(parse_reply(br#"{"service":"other"}"#, ip).is_none());
        assert!(parse_reply(b"HOMEFLIX_DISCOVER_V1", ip).is_none());
        let s = parse_reply(br#"{"service":"homeflix","name":" "}"#, ip).unwrap();
        assert_eq!(s.name, "192.168.0.2");
    }

    /// Talks to a fake server on loopback the way the real one answers.
    #[test]
    fn finds_a_server_over_udp() {
        let server = UdpSocket::bind("127.0.0.1:0").unwrap();
        let addr = server.local_addr().unwrap();
        std::thread::spawn(move || {
            let mut buf = [0u8; 64];
            if let Ok((n, from)) = server.recv_from(&mut buf) {
                if &buf[..n] == PROBE {
                    let _ = server.send_to(br#"{"service":"homeflix","name":"test","port":8252,"api_path":"/api"}"#, from);
                }
            }
        });
        let client = UdpSocket::bind("127.0.0.1:0").unwrap();
        client.set_read_timeout(Some(Duration::from_secs(2))).unwrap();
        client.send_to(PROBE, addr).unwrap();
        let mut buf = [0u8; 2048];
        let (n, from) = client.recv_from(&mut buf).unwrap();
        let s = parse_reply(&buf[..n], from.ip()).unwrap();
        assert_eq!(s.url, "http://127.0.0.1:3008");
    }
}
