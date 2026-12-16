//! The macOS menu bar menus (with the usual shortcuts) and the tray /
//! menu bar icon on every platform.

// The app menus only exist on macOS; Windows and Linux get the tray menu.
#![cfg_attr(not(target_os = "macos"), allow(dead_code, unused_imports))]

use tauri::image::Image;
use tauri::menu::{
    AboutMetadata, CheckMenuItem, Menu, MenuEvent, MenuItem, PredefinedMenuItem, Submenu, SubmenuBuilder,
};
use tauri::tray::TrayIconBuilder;
use tauri::{AppHandle, Manager, Wry};

use crate::{media, open_connect_screen, open_path, page_eval, set_media_keys, show_window, AppState};

/// The two switches, kept so the tray and the app menu stay in step.
pub struct Toggles {
    notify: Vec<CheckMenuItem<Wry>>,
    keys: Vec<CheckMenuItem<Wry>>,
}

fn nav(app: &AppHandle, id: &str, label: &str, path: &str, accel: Option<&str>) -> tauri::Result<MenuItem<Wry>> {
    MenuItem::with_id(app, format!("nav:{path}:{id}"), label, true, accel)
}

fn go_menu(app: &AppHandle) -> tauri::Result<Submenu<Wry>> {
    SubmenuBuilder::new(app, "Go")
        .item(&nav(app, "home", "Home", "/", Some("CmdOrCtrl+1"))?)
        .item(&nav(app, "movies", "Movies", "/movies", Some("CmdOrCtrl+2"))?)
        .item(&nav(app, "shows", "TV Shows", "/tv-shows", Some("CmdOrCtrl+3"))?)
        .item(&nav(app, "new", "New & Popular", "/new-popular", Some("CmdOrCtrl+4"))?)
        .item(&nav(app, "list", "My List", "/my-list", Some("CmdOrCtrl+5"))?)
        .item(&nav(app, "browse", "Library", "/browse", Some("CmdOrCtrl+6"))?)
        .item(&nav(app, "trailers", "Trailers", "/trailers", Some("CmdOrCtrl+7"))?)
        .item(&nav(app, "live", "Live TV", "/live", Some("CmdOrCtrl+8"))?)
        .separator()
        .item(&nav(app, "search", "Search", "/search", Some("CmdOrCtrl+F"))?)
        .item(&nav(app, "notifications", "Notifications", "/notifications", Some("CmdOrCtrl+Shift+N"))?)
        .separator()
        .item(&MenuItem::with_id(app, "page:back", "Back", true, Some("CmdOrCtrl+["))?)
        .item(&MenuItem::with_id(app, "page:forward", "Forward", true, Some("CmdOrCtrl+]"))?)
        .item(&MenuItem::with_id(app, "page:reload", "Reload", true, Some("CmdOrCtrl+R"))?)
        .build()
}

fn playback_menu(app: &AppHandle) -> tauri::Result<Submenu<Wry>> {
    SubmenuBuilder::new(app, "Playback")
        .item(&MenuItem::with_id(app, "media:toggle", "Play / Pause", true, None::<&str>)?)
        .item(&MenuItem::with_id(app, "media:back", "Back 10 Seconds", true, None::<&str>)?)
        .item(&MenuItem::with_id(app, "media:forward", "Forward 10 Seconds", true, None::<&str>)?)
        .item(&MenuItem::with_id(app, "media:mute", "Mute / Unmute", true, None::<&str>)?)
        .build()
}

/// Builds and installs the menus and the tray icon.
pub fn install(app: &AppHandle) -> tauri::Result<()> {
    let (notify_on, keys_on) = {
        let state = app.state::<AppState>();
        let s = state.settings.lock().expect("settings");
        (s.notify, s.media_keys)
    };
    let mut toggles = Toggles { notify: Vec::new(), keys: Vec::new() };

    // ---- macOS menu bar ----
    #[cfg(target_os = "macos")]
    {
        let notify = CheckMenuItem::with_id(app, "toggle:notify", "Alerts for New Titles", true, notify_on, None::<&str>)?;
        let keys = CheckMenuItem::with_id(app, "toggle:keys", "Media Keys Control HomeFlix", true, keys_on, None::<&str>)?;
        let app_menu = SubmenuBuilder::new(app, "HomeFlix")
            .item(&PredefinedMenuItem::about(
                app,
                Some("About HomeFlix"),
                Some(AboutMetadata { name: Some("HomeFlix".into()), ..Default::default() }),
            )?)
            .separator()
            .item(&nav(app, "settings", "Settings…", "/settings", Some("CmdOrCtrl+,"))?)
            .item(&MenuItem::with_id(app, "server:change", "Change Server…", true, Some("CmdOrCtrl+Shift+S"))?)
            .item(&notify)
            .item(&keys)
            .separator()
            .services()
            .separator()
            .hide()
            .hide_others()
            .show_all()
            .separator()
            .quit()
            .build()?;
        let edit = SubmenuBuilder::new(app, "Edit").undo().redo().separator().cut().copy().paste().select_all().build()?;
        let view = SubmenuBuilder::new(app, "View").fullscreen().build()?;
        let window = SubmenuBuilder::new(app, "Window")
            .minimize()
            .maximize()
            .separator()
            .item(&MenuItem::with_id(app, "window:show", "HomeFlix", true, Some("CmdOrCtrl+0"))?)
            .separator()
            .close_window()
            .build()?;
        let menu = Menu::with_items(app, &[&app_menu, &edit, &view, &go_menu(app)?, &playback_menu(app)?, &window])?;
        app.set_menu(menu)?;
        toggles.notify.push(notify);
        toggles.keys.push(keys);
    }

    // ---- Tray / menu bar icon ----
    let notify = CheckMenuItem::with_id(app, "toggle:notify", "Alerts for New Titles", true, notify_on, None::<&str>)?;
    let keys = CheckMenuItem::with_id(app, "toggle:keys", "Media Keys", true, keys_on, None::<&str>)?;
    let tray_menu = Menu::with_items(
        app,
        &[
            &MenuItem::with_id(app, "window:show", "Open HomeFlix", true, None::<&str>)?,
            &PredefinedMenuItem::separator(app)?,
            &MenuItem::with_id(app, "media:toggle", "Play / Pause", true, None::<&str>)?,
            &nav(app, "tray-search", "Search…", "/search", None)?,
            &nav(app, "tray-new", "New Arrivals", "/notifications", None)?,
            &nav(app, "tray-home", "Continue Watching", "/", None)?,
            &PredefinedMenuItem::separator(app)?,
            &notify,
            &keys,
            &MenuItem::with_id(app, "server:change", "Change Server…", true, None::<&str>)?,
            &PredefinedMenuItem::separator(app)?,
            &MenuItem::with_id(app, "app:quit", "Quit HomeFlix", true, None::<&str>)?,
        ],
    )?;
    toggles.notify.push(notify);
    toggles.keys.push(keys);
    app.manage(toggles);

    // macOS: a black template the system tints; elsewhere the colour app icon,
    // which reads on both light and dark panels.
    #[cfg(target_os = "macos")]
    let icon = Image::from_bytes(include_bytes!("../icons/tray.png"))?;
    #[cfg(not(target_os = "macos"))]
    let icon = Image::from_bytes(include_bytes!("../icons/32x32.png"))?;
    // On macOS the icon is a template, so it turns white in a dark menu bar.
    TrayIconBuilder::with_id("homeflix")
        .icon_templated(icon)
        .tooltip("HomeFlix")
        .menu(&tray_menu)
        .show_menu_on_left_click(true)
        .build(app)?;

    app.on_menu_event(handle_menu);
    Ok(())
}

fn flip(app: &AppHandle, which: &str) {
    let state = app.state::<AppState>();
    let on = {
        let mut s = match state.settings.lock() {
            Ok(s) => s,
            Err(_) => return,
        };
        let on = if which == "notify" {
            s.notify = !s.notify;
            s.notify
        } else {
            s.media_keys = !s.media_keys;
            s.media_keys
        };
        s.save(&state.path);
        on
    };
    let toggles = app.state::<Toggles>();
    let items = if which == "notify" { &toggles.notify } else { &toggles.keys };
    for item in items {
        let _ = item.set_checked(on);
    }
    if which == "keys" {
        set_media_keys(app, on);
    }
}

fn handle_menu(app: &AppHandle, event: MenuEvent) {
    let id = event.id().as_ref();
    if let Some(rest) = id.strip_prefix("nav:") {
        let path = rest.rsplit_once(':').map(|(p, _)| p).unwrap_or(rest);
        open_path(app, path);
        return;
    }
    match id {
        "page:back" => page_eval(app, "history.back()"),
        "page:forward" => page_eval(app, "history.forward()"),
        "page:reload" => page_eval(app, "location.reload()"),
        "media:toggle" => media(app, "toggle"),
        "media:back" => media(app, "back"),
        "media:forward" => media(app, "forward"),
        "media:mute" => media(app, "mute"),
        "server:change" => open_connect_screen(app),
        "window:show" => show_window(app),
        "toggle:notify" => flip(app, "notify"),
        "toggle:keys" => flip(app, "keys"),
        "app:quit" => app.exit(0),
        _ => {}
    }
}
