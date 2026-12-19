// Run with node --experimental-strip-types --test tests/subtitles.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { cleanCue, parseSubtitles, activeText, labelTracks, sizes } from "../src/components/player/subtitles.ts";

test("clean formatting, empty lines, and escaped markup without losing dialogue", () => {
  assert.equal(cleanCue(String.raw`{\an8}<font color="red"><i>One</i></font>\N{\b1}\N<b>Two</b><br/>Three &amp; four`),
    "One\nTwo\nThree & four");
  assert.equal(cleanCue("&lt;i&gt;No tags&lt;/i&gt;"), "No tags");
});

test("SRT overlap, exact end boundaries and backwards seeking", () => {
  const cues = parseSubtitles("1\r\n00:00:01,000 --> 00:00:04,000\r\nFirst\r\n\r\n2\r\n00:00:02,000 --> 00:00:03,000\r\nSecond");
  assert.equal(activeText(cues, 2), "First\nSecond");
  assert.equal(activeText(cues, 3), "First");
  assert.equal(activeText(cues, 4), "");
  assert.equal(activeText(cues, 1), "First");
});

test("WebVTT settings, empty cues and ASS dialogue", () => {
  assert.equal(activeText(parseSubtitles("WEBVTT\n\n00:01.100 --> 00:02.300 align:center\n<v Voice>Hi\nthere"), 2), "Hi\nthere");
  assert.deepEqual(parseSubtitles("00:00.000 --> 00:02.000\n<i></i>"), []);
  assert.equal(activeText(parseSubtitles("[Events]\nDialogue: 0,0:00:00.00,0:00:03.20,Default,,0,0,0,,Hi, there"), 1), "Hi, there");
});

test("labels preserve track IDs and omit release names and Bengali choices", () => {
  const input = ["en", "bn", "eng", "ben", "Bangla", "Bengali", "Hindi", "release.mkv.srt"];
  const tracks = labelTracks(input.map((language, id) => ({ id, language, title: "never show.srt" })));
  assert.deepEqual(tracks.map(t => [t.id, t.label]), [[0,"English"],[2,"English 2"],[6,"Hindi"],[7,"Unknown"]]);
  assert.deepEqual(Object.values(sizes), [0.04, 0.048, 0.058]);
});
