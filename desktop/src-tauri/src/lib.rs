//! HomeFlix desktop: a native window, menus and tray around the HomeFlix web
//! app. The app ships only its connect screen (../ui); everything else is the
//! live web app from the server, so web changes show up with no app update.

mod config;
mod discovery;
mod menus;
mod watcher;

use std::collections::HashSet;
use std::path::PathBuf;
use std::sync::Mutex;
use std::time::Duration;

use tauri::ipc::CapabilityBuilder;
use tauri::webview::PageLoadEvent;
use tauri::{AppHandle, Manager, RunEvent, Url, WebviewWindow, WebviewWindowBuilder, WindowEvent};
use tauri_plugin_global_shortcut::{Code, GlobalShortcutExt, Shortcut, ShortcutState};

/// Injected into every page the window loads (see desktop.js).
const DESKTOP_JS: &str = include_str!("../desktop.js");

pub struct AppState {
    pub settings: Mutex<config::Settings>,
    pub path: PathBuf,
    /// Server origins that have been given window dragging.
    granted: Mutex<HashSet<String>>,
}

impl AppState {
    pub fn base(&self) -> Option<String> {
        self.settings.lock().ok().and_then(|s| s.url.clone())
    }
}

pub fn main_window(app: &AppHandle) -> Option<WebviewWindow> {
    app.get_webview_window("main")
}

pub fn show_window(app: &AppHandle) {
    if let Some(w) = main_window(app) {
        let _ = w.unminimize();
        let _ = w.show();
        let _ = w.set_focus();
    }
}

/// The built-in connect screen. `change` skips the automatic reconnect.
fn connect_page(change: bool) -> Url {
    let base = if cfg!(windows) { "http://tauri.localhost/index.html" } else { "tauri://localhost/index.html" };
    let url = if change { format!("{base}?change=1") } else { base.to_string() };
    url.parse().expect("valid built-in url")
}

pub fn open_connect_screen(app: &AppHandle) {
    if let Some(w) = main_window(app) {
        let _ = w.navigate(connect_page(true));
        show_window(app);
    }
}

/// Opens a page of the web app, e.g. "/search".
pub fn open_path(app: &AppHandle, path: &str) {
    let Some(base) = app.state::<AppState>().base() else {
        open_connect_screen(app);
        return;
    };
    if let Some(w) = main_window(app) {
        if let Ok(url) = format!("{base}{path}").parse::<Url>() {
            grant_server(app, &base);
            let _ = w.navigate(url);
        }
        show_window(app);
    }
}

/// Runs a small script in the page (back, reload, play/pause).
pub fn page_eval(app: &AppHandle, js: &str) {
    if let Some(w) = main_window(app) {
        let _ = w.eval(js);
    }
}

pub fn media(app: &AppHandle, action: &str) {
    page_eval(app, &format!("window.__hfx && window.__hfx.media({action:?})"));
}

/// Pages from the server get exactly two app permissions: dragging the
/// window from the top bar and double-click to zoom, because the title bar
/// is drawn over the page on macOS. Nothing else on the server can reach the app.
fn grant_server(app: &AppHandle, base: &str) {
    let state = app.state::<AppState>();
    let mut granted = match state.granted.lock() {
        Ok(g) => g,
        Err(_) => return,
    };
    if granted.contains(base) {
        return;
    }
    let id = format!("server-{}", granted.len() + 1);
    let capability = CapabilityBuilder::new(id)
        .remote(format!("{base}/*"))
        .window("main")
        .permission("core:window:allow-start-dragging")
        .permission("core:window:allow-toggle-maximize");
    match app.add_capability(capability) {
        Ok(_) => {
            granted.insert(base.to_string());
        }
        Err(e) => eprintln!("homeflix: couldn't allow window dragging for {base}: {e}"),
    }
}

async fn reachable(url: &str) -> Result<(), String> {
    let client = reqwest::Client::builder()
        .timeout(Duration::from_secs(5))
        .build()
        .map_err(|e| e.to_string())?;
    match client.get(url).send().await {
        Ok(r) if r.status().as_u16() < 500 => Ok(()),
        Ok(r) => Err(format!("The server at {url} answered with an error ({}).", r.status().as_u16())),
        Err(_) => Err(format!("Couldn't reach {url}. Check that the server is on and this computer is on the same network.")),
    }
}

// ---- Commands for the connect screen (local page only) ----

#[tauri::command]
fn saved_server(state: tauri::State<AppState>) -> Option<String> {
    state.base()
}

#[tauri::command]
async fn find_servers() -> Result<Vec<discovery::Server>, String> {
    tauri::async_runtime::spawn_blocking(|| discovery::discover(Duration::from_millis(2500)))
        .await
        .map_err(|e| e.to_string())?
}

#[tauri::command]
async fn connect(app: AppHandle, address: String) -> Result<String, String> {
    let url = config::normalize(&address)?;
    reachable(&url).await?;
    {
        let state = app.state::<AppState>();
        let mut s = state.settings.lock().map_err(|_| "settings are busy".to_string())?;
        if s.url.as_deref() != Some(url.as_str()) {
            // A new server: start fresh so its existing titles aren't announced.
            s.url = Some(url.clone());
            s.primed = false;
            s.seen.clear();
        }
        s.save(&state.path);
    }
    grant_server(&app, &url);
    let target: Url = format!("{url}/").parse().map_err(|_| "bad address".to_string())?;
    main_window(&app).ok_or("the window is gone")?.navigate(target).map_err(|e| e.to_string())?;
    Ok(url)
}

// ---- Media keys ----

pub fn set_media_keys(app: &AppHandle, on: bool) {
    let shortcuts = [
        Shortcut::new(None, Code::MediaPlayPause),
        Shortcut::new(None, Code::MediaTrackNext),
        Shortcut::new(None, Code::MediaTrackPrevious),
    ];
    let gs = app.global_shortcut();
    for s in shortcuts {
        let result = if on {
            if gs.is_registered(s) {
                Ok(())
            } else {
                gs.register(s)
            }
        } else if gs.is_registered(s) {
            gs.unregister(s)
        } else {
            Ok(())
        };
        if let Err(e) = result {
            eprintln!("homeflix: media key {s:?}: {e}");
        }
    }
}

pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| show_window(app)))
        // Size, position, maximized and full screen come back on launch;
        // showing waits for the first paint (below), so there's no flash.
        .plugin(
            tauri_plugin_window_state::Builder::default()
                .with_state_flags(tauri_plugin_window_state::StateFlags::all() & !tauri_plugin_window_state::StateFlags::VISIBLE)
                .build(),
        )
        .plugin(tauri_plugin_notification::init())
        .plugin(
            tauri_plugin_global_shortcut::Builder::new()
                .with_handler(|app, shortcut, event| {
                    if event.state() != ShortcutState::Pressed {
                        return;
                    }
                    if shortcut.matches(tauri_plugin_global_shortcut::Modifiers::empty(), Code::MediaPlayPause) {
                        media(app, "toggle");
                    } else if shortcut.matches(tauri_plugin_global_shortcut::Modifiers::empty(), Code::MediaTrackNext) {
                        media(app, "forward");
                    } else if shortcut.matches(tauri_plugin_global_shortcut::Modifiers::empty(), Code::MediaTrackPrevious) {
                        media(app, "back");
                    }
                })
                .build(),
        )
        .invoke_handler(tauri::generate_handler![saved_server, find_servers, connect])
        .setup(|app| {
            let path = app.path().app_config_dir()?.join("settings.json");
            let settings = config::Settings::load(&path);
            let media_keys = settings.media_keys;
            let saved = settings.url.clone();
            app.manage(AppState { settings: Mutex::new(settings), path, granted: Mutex::new(HashSet::new()) });
            let handle = app.handle().clone();
            if let Some(base) = &saved {
                grant_server(&handle, base);
            }

            // The window starts hidden and appears once the dark connect
            // screen has painted, so there is never a white flash.
            let config = app
                .config()
                .app
                .windows
                .iter()
                .find(|w| w.label == "main")
                .cloned()
                .expect("main window in tauri.conf.json");
            let shown = std::sync::Arc::new(std::sync::atomic::AtomicBool::new(false));
            WebviewWindowBuilder::from_config(&handle, &config)?
                .initialization_script(DESKTOP_JS)
                .on_page_load(move |w, payload| {
                    if payload.event() == PageLoadEvent::Finished && !shown.swap(true, std::sync::atomic::Ordering::SeqCst) {
                        let _ = w.show();
                        let _ = w.set_focus();
                    }
                })
                .build()?;

            menus::install(&handle)?;
            set_media_keys(&handle, media_keys);
            tauri::async_runtime::spawn(watcher::run(handle));
            Ok(())
        })
        .on_window_event(|window, event| {
            // Closing the window keeps HomeFlix in the tray/menu bar,
            // like other streaming apps; Quit ends it.
            if let WindowEvent::CloseRequested { api, .. } = event {
                if window.label() == "main" {
                    api.prevent_close();
                    let _ = window.hide();
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building HomeFlix")
        .run(|_app, _event| {
            #[cfg(target_os = "macos")]
            if let RunEvent::Reopen { .. } = _event {
                show_window(_app);
            }
            #[cfg(not(target_os = "macos"))]
            let _: Option<&RunEvent> = None;
        });
}
