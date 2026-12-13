import { NextRequest, NextResponse } from 'next/server';
import { createHash, createHmac, timingSafeEqual } from 'crypto';
import { readFileSync, lstatSync } from 'fs';

const HASH_FILE = '/home/azad/.homeflix-pin-hash';

function sha256(value: string) {
  return createHash('sha256').update(value).digest('hex');
}

function getExpectedHash(): string {
  try {
    return readFileSync(HASH_FILE, 'utf-8').trim();
  } catch {
    // Fall back to env var default
    const pin = process.env.SETTINGS_PIN;
    if (!pin) throw new Error('SETTINGS_PIN not set');
    return sha256(pin);
  }
}

export async function POST(req: NextRequest) {
  try {
    const { pin } = await req.json();
    if (!pin || !/^\d{4}$/.test(pin)) {
      return NextResponse.json({ ok: false }, { status: 400 });
    }

    const entered = Buffer.from(sha256(pin));
    const expected = Buffer.from(getExpectedHash());

    // Constant-time comparison to prevent timing attacks
    const ok = entered.length === expected.length && timingSafeEqual(entered, expected);
    const response = NextResponse.json({ ok }, { headers: { "Cache-Control": "private, no-store" } });
    if (ok) {
      // An ISP build shares a local signing key with Go. It never leaves the host.
      try {
        const path = process.cwd() + "/../backend/.env.isp-session.local";
        let key = process.env.HOMEFLIX_SETTINGS_SIGNING_KEY;
        if (!key) {
          const info = lstatSync(path);
          if (info.isFile() && !(info.mode & 0o077)) key = readFileSync(path, "utf8").trim();
        }
        if (key && /^[a-f0-9]{64}$/.test(key)) {
          const maxAge = 6 * 3600;
          const expiry = Math.floor(Date.now() / 1000) + maxAge;
          const signature = createHmac("sha256", key).update("homeflix-settings-v1:" + expiry).digest("base64url");
          response.cookies.set("hf_settings", expiry + "." + signature, {
            path: "/api/admin/external", httpOnly: true, sameSite: "strict", maxAge,
            secure: req.nextUrl.protocol === "https:",
          });
        }
      } catch {
        // The ISP feature is optional. Its absence must never lock Settings.
      }
    }
    return response;
  } catch {
    return NextResponse.json({ ok: false }, { status: 500 });
  }
}
