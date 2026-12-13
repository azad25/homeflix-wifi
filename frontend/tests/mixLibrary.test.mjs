import test from "node:test";
import assert from "node:assert/strict";
import { mixLibrary } from "../src/lib/mixLibrary.ts";

const a = { title:"One", year:2025, series:false, href:"/movie/1", rating:6 };
const b = { ...a, title:"Two", href:"/movie/2" };
const c = { ...a, title:"Three", href:"/movie/1600000004", rating:9 };

test("alternates sources and keeps the local copy of a duplicate", () => {
  const duplicate = { ...a, title:" ONE ", href:"/movie/1600000002" };
  assert.deepEqual(mixLibrary([a,b],[duplicate,c,c],10),[a,c,b]);
});
test("preserves remakes and series while suppressing aliases", () => {
  const show = {...a,series:true,href:"/tv-series/1"};
  const remake = {...a,year:2026,href:c.href};
  assert.deepEqual(mixLibrary([a],[show,remake,{...c,href:a.href}],9),[a,show,remake]);
});
test("ranks before limiting and works with either catalog missing", () => {
  assert.deepEqual(mixLibrary([a,b],[c],1,true),[c]);
  assert.deepEqual(mixLibrary([a,b],[],3),[a,b]);
  assert.deepEqual(mixLibrary([],[c],3),[c]);
});
