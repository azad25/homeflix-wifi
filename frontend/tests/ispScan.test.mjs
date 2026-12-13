import assert from "node:assert/strict";
import test from "node:test";
import { scanPages } from "../src/lib/ispScan.ts";

const seed = (pages=[]) => ({page:"/movies",title:"Library",pages,entries:[],limited:false});
const response = (page,paths,links=[]) => ({...seed(links),page,entries:paths.map(path=>({path}))});

test("one page reports discovery without visiting linked pages",async()=>{
  const events=[];
  const {result}=await scanPages(seed(),false,new Set(),new AbortController(),async p=>response(p,["/a.mp4"],["/movies/film"]),s=>events.push(s),0);
  assert.deepEqual(events.map(e=>e.phase),["Scanning","Completed"]);
  assert.equal(events[0].current,"/movies");
  assert.equal(events.at(-1).pending,1);
  assert.equal(events.at(-1).checked,1);
  assert.equal(result.entries.length,1);
});

test("linked scan separates partial failure from successful checks, deduplicates paths",async()=>{
  const events=[];
  const {result}=await scanPages(seed(["/a","/b","/c"]),true,new Set(),new AbortController(),async p=>{
    if(p==="/b")throw Error("unavailable");
    return response(p,["/same.mp4"],["/a"]);
  },s=>events.push(s),0);
  const last=events.at(-1);
  assert.equal(last.phase,"Partial");
  assert.equal(last.checked,3);
  assert.equal(last.failed,1);
  assert.equal(last.found,1);
  assert.equal(result.entries.length,1);
});

test("stop cancels current request and keeps remaining queue and earlier results",async()=>{
  const ctrl=new AbortController(),events=[];
  const {result}=await scanPages(seed(["/one","/two","/three"]),true,new Set(),ctrl,async(p,signal)=>{
    if(p==="/two"){ctrl.abort();signal.throwIfAborted()}
    return response(p,["/one.mp4"]);
  },s=>events.push(s),0);
  assert.equal(events.at(-1).phase,"Stopped");
  assert.equal(events.at(-1).checked,1);
  assert.equal(events.at(-1).failed,0);
  assert.deepEqual(result.pages,["/two","/three"]);
  assert.equal(result.entries.length,1);
});

test("limits linked scans and stops after three failures",async()=>{
  const links=Array.from({length:12},(_,i)=>"/movies/"+i);
  for(const failing of [true,false]){
    let status;
    const {result}=await scanPages(seed(links),true,new Set(),new AbortController(),async p=>{
      if(failing)throw Error("unavailable");
      return response(p,[]);
    },s=>status=s,0);
    assert.equal(status.phase,failing?"Failed":"Completed");
    assert.equal(status.checked,failing?3:10);
    assert.equal(result.pages.length,failing?9:2);
  }
});
