// Privacy guard, browser side (docs/PRIVACY_GUARD.md).
//
// The server decides the switches (Settings > Privacy). The boot script below
// reads them from localStorage at once, so the very first picture already uses
// the server's TMDB cache when that switch is on, and refreshes them from GET /api/privacy for the
// next page load.

export interface PrivacyFlags {
  image_proxy: boolean;
  nocookie_youtube: boolean;
  block_web_fonts: boolean;
}

export const PRIVACY_KEY = "homeflix-privacy";
// All off unless switched on in Settings > Privacy: each one changes how pages load.
const DEFAULTS: PrivacyFlags = { image_proxy: false, nocookie_youtube: false, block_web_fonts: false };

export function privacyFlags(): PrivacyFlags {
  if (typeof window === "undefined") return DEFAULTS;
  try {
    const saved = JSON.parse(localStorage.getItem(PRIVACY_KEY) || "{}") || {};
    return {
      image_proxy: saved.image_proxy === true,
      nocookie_youtube: saved.nocookie_youtube === true,
      block_web_fonts: saved.block_web_fonts === true,
    };
  } catch {
    return DEFAULTS;
  }
}

/** The YouTube host for players and embeds: youtube-nocookie.com unless switched off. */
export function youtubeHost(): string {
  return privacyFlags().nocookie_youtube ? "https://www.youtube-nocookie.com" : "https://www.youtube.com";
}

/** Adds the privacy-friendly host to YT.Player options that don't name one. */
export function withPrivacyHost<T extends Record<string, any>>(opts: T): T {
  if (!opts || opts.host || !privacyFlags().nocookie_youtube) return opts;
  return { ...opts, host: "https://www.youtube-nocookie.com" };
}

/** Rewrites a TMDB picture address to the server's cache (when the switch is on). */
export function tmdbImage(url: string): string {
  if (typeof window !== "undefined" && typeof (window as any).__hfxImg === "function") return (window as any).__hfxImg(url);
  return url;
}

// Runs in <head> before anything else (see app/layout.tsx). It routes every
// image.tmdb.org picture the page asks for (img src/srcset, CSS backgrounds,
// video posters, fetch) to the server's cache, so TMDB never sees the browser.
export const PRIVACY_BOOT_SCRIPT = `(function(){try{
var k=${JSON.stringify(PRIVACY_KEY)},cfg={};try{cfg=JSON.parse(localStorage.getItem(k)||'{}')||{}}catch(e){}
var h=location.hostname,local=h==='localhost'||h==='127.0.0.1'||/^192\\.168\\./.test(h)||/^10\\./.test(h)||/^172\\.(1[6-9]|2\\d|3[01])\\./.test(h);
var api=local?'http://'+h+':8252':location.origin;
try{window.fetch(api+'/api/privacy',{cache:'no-store'}).then(function(r){return r.ok?r.json():null}).then(function(d){if(d&&typeof d==='object')localStorage.setItem(k,JSON.stringify({image_proxy:d.image_proxy===true,nocookie_youtube:d.nocookie_youtube===true,block_web_fonts:d.block_web_fonts===true}))}).catch(function(){})}catch(e){}
if(cfg.image_proxy!==true){try{var pc=document.createElement('link');pc.rel='preconnect';pc.href='https://image.tmdb.org';document.head.appendChild(pc)}catch(e){}return}
var base=api+'/api/img/tmdb/';
var re=/https?:\\/\\/image\\.tmdb\\.org\\/t\\/p\\//g;
function fix(v){return typeof v==='string'&&v.indexOf('image.tmdb.org/t/p/')>-1?v.replace(re,base):v}
window.__hfxImg=fix;
function wrap(o,p){if(!o)return;var x=o,d;while(x&&!(d=Object.getOwnPropertyDescriptor(x,p)))x=Object.getPrototypeOf(x);if(!d||!d.set||!d.configurable)return;Object.defineProperty(x,p,{configurable:true,enumerable:d.enumerable,get:d.get,set:function(v){d.set.call(this,fix(v))}})}
wrap(HTMLImageElement.prototype,'src');wrap(HTMLImageElement.prototype,'srcset');
wrap(HTMLSourceElement.prototype,'src');wrap(HTMLSourceElement.prototype,'srcset');
wrap(HTMLVideoElement.prototype,'poster');wrap(HTMLLinkElement.prototype,'href');
var st=Object.getPrototypeOf(document.documentElement.style);
['backgroundImage','background','cssText','content','listStyleImage','borderImage','borderImageSource','maskImage','webkitMaskImage'].forEach(function(p){wrap(st,p)});
var sp=CSSStyleDeclaration.prototype.setProperty;CSSStyleDeclaration.prototype.setProperty=function(n,v,pr){return sp.call(this,n,fix(v),pr)};
var sa=Element.prototype.setAttribute;Element.prototype.setAttribute=function(n,v){var l=String(n).toLowerCase();if(l==='src'||l==='srcset'||l==='style'||l==='poster'||l==='href'||l==='xlink:href')v=fix(v);return sa.call(this,n,v)};
var f=window.fetch;if(f)window.fetch=function(i,o){if(typeof i==='string')i=fix(i);else if(i&&i.href&&String(i.href).indexOf('image.tmdb.org/t/p/')>-1)i=fix(String(i.href));return f.call(this,i,o)};
function scan(el){if(!el||el.nodeType!==1)return;var a=['src','srcset','style','poster'];for(var i=0;i<a.length;i++){var v=el.getAttribute(a[i]);if(v&&v.indexOf('image.tmdb.org/t/p/')>-1)sa.call(el,a[i],fix(v))}}
new MutationObserver(function(ms){for(var i=0;i<ms.length;i++){var m=ms[i];if(m.type==='attributes')scan(m.target);else for(var j=0;j<m.addedNodes.length;j++){var n=m.addedNodes[j];scan(n);if(n.querySelectorAll){var q=n.querySelectorAll('[src*="image.tmdb.org"],[srcset*="image.tmdb.org"],[style*="image.tmdb.org"],[poster*="image.tmdb.org"]');for(var z=0;z<q.length;z++)scan(q[z])}}}}).observe(document.documentElement,{subtree:true,childList:true,attributes:true,attributeFilter:['src','srcset','poster']});
}catch(e){}})();`;
