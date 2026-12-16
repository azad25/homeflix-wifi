//! Watches the server for new titles and posts desktop notifications.
//!
//! Every minute it asks /api/library/version (a tiny answer). When that
//! changes, and every ten minutes anyway (ISP arrivals), it reads
//! /api/notifications and announces arrivals it hasn't shown before.
//! It uses plain HTTP polling rather than the cast WebSocket, because the
//! server lists every cast-socket connection as a TV you can cast to.

use std::time::Duration;

use serde::Deserialize;
use tauri::{AppHandle, Manager};
use tauri_plugin_notification::NotificationExt;

use crate::AppState;

const ARRIVAL_TYPES: [&str; 3] = ["new_movies", "new_episodes", "recently_added"];

#[derive(Debug, Deserialize)]
struct Version {
    #[serde(default)]
    version: String,
}

#[derive(Debug, Deserialize)]
struct List {
    #[serde(default)]
    notifications: Vec<Item>,
}

#[derive(Debug, Deserialize)]
pub struct Item {
    #[serde(default)]
    id: String,
    #[serde(default, rename = "type")]
    kind: String,
    #[serde(default)]
    title: String,
    #[serde(default)]
    message: String,
    #[serde(default)]
    series_name: String,
}

/// What a notification says for one arrival.
pub fn describe(item: &Item) -> (String, String) {
    let title = if item.title.trim().is_empty() { item.series_name.trim() } else { item.title.trim() };
    let body = match item.kind.as_str() {
        "new_episodes" => "New episodes on HomeFlix".to_string(),
        _ if !item.message.trim().is_empty() => item.message.trim().to_string(),
        _ => "New on HomeFlix".to_string(),
    };
    (title.to_string(), body)
}

pub async fn run(app: AppHandle) {
    let client = match reqwest::Client::builder().timeout(Duration::from_secs(10)).build() {
        Ok(c) => c,
        Err(e) => {
            eprintln!("homeflix: watcher off: {e}");
            return;
        }
    };
    let mut last_version: Option<String> = None;
    let mut last_base: Option<String> = None;
    let mut tick: u64 = 0;
    // Give the window a moment to connect first.
    tokio::time::sleep(Duration::from_secs(15)).await;
    loop {
        let base = app.state::<AppState>().base();
        if let Some(base) = base {
            if last_base.as_deref() != Some(base.as_str()) {
                last_version = None;
                last_base = Some(base.clone());
            }
            let version = match client.get(format!("{base}/api/library/version")).send().await {
                Ok(r) if r.status().is_success() => r.json::<Version>().await.ok().map(|v| v.version),
                _ => None,
            };
            let changed = version.is_some() && version != last_version;
            if changed || tick % 10 == 0 {
                check(&app, &client, &base).await;
            }
            if version.is_some() {
                last_version = version;
            }
        }
        tick += 1;
        tokio::time::sleep(Duration::from_secs(60)).await;
    }
}

async fn check(app: &AppHandle, client: &reqwest::Client, base: &str) {
    let list = match client.get(format!("{base}/api/notifications?limit=40")).send().await {
        Ok(r) if r.status().is_success() => match r.json::<List>().await {
            Ok(l) => l,
            Err(_) => return,
        },
        _ => return,
    };
    let fresh: Vec<&Item> = {
        let state = app.state::<AppState>();
        let mut s = match state.settings.lock() {
            Ok(s) => s,
            Err(_) => return,
        };
        // The window may have switched servers while we were asking.
        if s.url.as_deref() != Some(base) {
            return;
        }
        let primed = s.primed;
        let mut fresh = Vec::new();
        for item in list.notifications.iter().filter(|i| ARRIVAL_TYPES.contains(&i.kind.as_str()) && !i.id.is_empty()) {
            if !s.has_seen(&item.id) {
                s.mark_seen(&item.id);
                if primed && s.notify {
                    fresh.push(item);
                }
            }
        }
        s.primed = true;
        s.save(&state.path);
        fresh
    };
    if fresh.is_empty() {
        return;
    }
    if fresh.len() > 3 {
        let names: Vec<String> = fresh.iter().take(3).map(|i| describe(i).0).collect();
        let _ = app
            .notification()
            .builder()
            .title(format!("{} new titles on HomeFlix", fresh.len()))
            .body(format!("{} and more", names.join(", ")))
            .show();
        return;
    }
    for item in fresh {
        let (title, body) = describe(item);
        let _ = app.notification().builder().title(title).body(body).show();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_servers_notifications() {
        let json = r#"{"notifications":[
            {"id":"isp-1","type":"new_movies","title":"Dune","message":"New to stream","timestamp":1},
            {"id":"isp-2","type":"new_episodes","title":"","series_name":"Severance","message":"New episodes available"},
            {"id":"tmdb-1","type":"tmdb_trending","title":"Something"}],"count":3}"#;
        let list: List = serde_json::from_str(json).unwrap();
        assert_eq!(list.notifications.len(), 3);
        assert_eq!(describe(&list.notifications[0]), ("Dune".into(), "New to stream".into()));
        assert_eq!(describe(&list.notifications[1]), ("Severance".into(), "New episodes on HomeFlix".into()));
        let arrivals = list.notifications.iter().filter(|i| ARRIVAL_TYPES.contains(&i.kind.as_str())).count();
        assert_eq!(arrivals, 2);
    }
}
