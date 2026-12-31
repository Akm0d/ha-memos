import assert from "node:assert/strict";
import { chromium, request } from "playwright";
const origin = "http://127.0.0.1:19899";
const prefix = "/api/hassio_ingress/ci_session";
const standalone = await request.newContext({baseURL:"http://127.0.0.1:5230"});
const signIn = await standalone.post("/api/auth/signin", {
  data:{passwordCredentials:{username:"ciadmin",password:"ci-only-not-a-real-password"}},
});
assert.equal(signIn.status(),200,"standalone login failed");
const signed = await signIn.json();
assert.equal(signed.user.name,"users/ciadmin");
const create = await standalone.post("/api/users/ciadmin/personalAccessTokens",{
  headers:{Authorization:"Bearer "+signed.accessToken},
  data:{description:"CI Home Assistant enrollment",expiresInDays:1},
});
assert.equal(create.status(),200,"test PAT generation failed");
const {token} = await create.json();
assert.ok(token?.startsWith("memos_pat_"));
const browser = await chromium.launch({headless:true});
try {
  const alice = await browser.newContext();
  const page = await alice.newPage();
  await page.goto(origin+"/");
  const frame = page.frameLocator('iframe[title="Memos"]');
  await frame.getByLabel("Memos personal access token").fill(token);
  const currentUserRequest=page.waitForResponse(response => response.url().includes("AuthService/GetCurrentUser") && response.status()===200,{timeout:30000});
  await frame.getByRole("button",{name:"Link my account"}).click();
  await frame.locator("#root").waitFor({timeout:30000});
  const handle=await page.locator('iframe').elementHandle();
  const child=await handle.contentFrame();
  await currentUserRequest;
  await child.waitForFunction(()=>document.querySelector("#root")?.childElementCount>0 && !location.pathname.includes("/auth"));
  assert.equal(await child.evaluate(()=>window.__MEMOS_HA_IDENTITY__),true);
  const result=await child.evaluate(async(prefix)=>{
    const r=await fetch(prefix+"/api/auth/me",{headers:{Authorization:"Bearer spoofed-browser-token"}});
    return {status:r.status,body:await r.json(),html:document.documentElement.outerHTML,storage:JSON.stringify(localStorage)};
  },prefix);
  assert.equal(result.status,200);
  assert.equal(result.body.user.name,"users/ciadmin");
  assert.ok(!result.html.includes(token) && !result.storage.includes(token),"PAT leaked into frontend");
  const bob=await browser.newContext();
  await bob.addCookies([{name:"ci_user",value:"bob",url:origin}]);
  const denied=await bob.request.get(origin+prefix+"/api/auth/me",{headers:{"X-Remote-User-Id":"0123456789abcdef0123456789abcdef",Authorization:"Bearer "+token}});
  assert.equal(denied.status(),403,"unlinked HA user accessed linked account");
  const other=await bob.newPage();
  await other.goto(origin+"/");
  const bobFrame=other.frameLocator('iframe[title="Memos"]');
  await bobFrame.getByLabel("Memos personal access token").fill(token);
  await bobFrame.getByRole("button",{name:"Link my account"}).click();
  await bobFrame.getByRole("alert").waitFor();
  await child.goto(origin+prefix+"/__ha/account");
  await frame.getByRole("button",{name:"Unlink this account"}).click();
  await frame.getByLabel("Memos personal access token").waitFor();
  const after=await alice.request.get(origin+prefix+"/api/auth/me");
  assert.equal(after.status(),403,"unlinked account still usable");
  console.log("Verified real Memos account link, native iframe identity, spoof resistance and unlink.");
} finally {
  await browser.close();
  await standalone.dispose();
}
