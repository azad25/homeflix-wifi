//! Settings kept between runs, in the app's config folder as settings.json.

use serde::{Deserialize, Serialize};
use std::collections::VecDeque;
use std::fs;
use std::path::PathBuf;

/// How many notification ids we remember so the same title isn't announced twice.
const SEEN_LIMIT: usize = 500;

fn yes() -> bool {
    true
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Settings {
    /// The web app's origin, e.g. "http://192.168.0.109:3008".
    #[serde(default)]
    pub url: Option<String>,
    /// Post a desktop notification when new titles arrive.
    #[serde(default = "yes")]
    pub notify: bool,
    /// Let the keyboard's play/pause and next/previous keys control HomeFlix.
    #[serde(default = "yes")]
    pub media_keys: bool,
    /// Notification ids already shown (or already there on first run).
    #[serde(default)]
    pub seen: VecDeque<String>,
    /// False until the first look at the notifications list, which only
    /// records what is there, so a fresh install doesn't announce everything.
    #[serde(default)]
    pub primed: bool,
}

impl Default for Settings {
    fn default() -> Self {
        Settings { url: None, notify: true, media_keys: true, seen: VecDeque::new(), primed: false }
    }
}

impl Settings {
    pub fn load(path: &PathBuf) -> Settings {
        fs::read_to_string(path)
            .ok()
            .and_then(|s| serde_json::from_str(&s).ok())
            .unwrap_or_default()
    }

    pub fn save(&self, path: &PathBuf) {
        if let Some(dir) = path.parent() {
            let _ = fs::create_dir_all(dir);
        }
        if let Ok(text) = serde_json::to_string_pretty(self) {
            // Write beside, then rename, so a crash never leaves half a file.
            let tmp = path.with_extension("json.tmp");
            if fs::write(&tmp, text).is_ok() {
                let _ = fs::rename(&tmp, path);
            }
        }
    }

    pub fn has_seen(&self, id: &str) -> bool {
        self.seen.iter().any(|s| s == id)
    }

    pub fn mark_seen(&mut self, id: &str) {
        if self.has_seen(id) {
            return;
        }
        self.seen.push_back(id.to_string());
        while self.seen.len() > SEEN_LIMIT {
            self.seen.pop_front();
        }
    }
}

/// Turns what someone typed into the web app's origin.
/// "192.168.0.109" becomes "http://192.168.0.109:3008"; a full URL keeps its
/// scheme and port; any path is dropped.
pub fn normalize(input: &str) -> Result<String, String> {
    let text = input.trim().trim_end_matches('/');
    if text.is_empty() {
        return Err("Type the address of your HomeFlix server.".into());
    }
    let with_scheme = if text.contains("://") { text.to_string() } else { format!("http://{text}") };
    let mut url: tauri::Url = with_scheme.parse().map_err(|_| format!("\"{text}\" isn't an address."))?;
    if url.scheme() != "http" && url.scheme() != "https" {
        return Err("The address has to start with http:// or https://.".into());
    }
    if url.host_str().unwrap_or("").is_empty() {
        return Err(format!("\"{text}\" isn't an address."));
    }
    // The API port is easy to type by mistake; the window needs the web app.
    if url.port().is_none() && url.scheme() == "http" || url.port() == Some(8252) {
        let _ = url.set_port(Some(3008));
    }
    url.set_path("");
    url.set_query(None);
    url.set_fragment(None);
    Ok(url.as_str().trim_end_matches('/').to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn normalizes_addresses() {
        assert_eq!(normalize("192.168.0.109").unwrap(), "http://192.168.0.109:3008");
        assert_eq!(normalize(" http://192.168.0.109:3008/ ").unwrap(), "http://192.168.0.109:3008");
        assert_eq!(normalize("192.168.0.109:8252").unwrap(), "http://192.168.0.109:3008");
        assert_eq!(normalize("http://homeflix.local:3008/browse?x=1").unwrap(), "http://homeflix.local:3008");
        assert_eq!(normalize("https://flix.example.com").unwrap(), "https://flix.example.com");
        assert!(normalize("").is_err());
        assert!(normalize("ftp://x").is_err());
    }

    #[test]
    fn remembers_a_bounded_set() {
        let mut s = Settings::default();
        for i in 0..(SEEN_LIMIT + 10) {
            s.mark_seen(&i.to_string());
        }
        s.mark_seen("10");
        assert_eq!(s.seen.len(), SEEN_LIMIT);
        assert!(!s.has_seen("0"));
        assert!(s.has_seen("10"));
    }
}
