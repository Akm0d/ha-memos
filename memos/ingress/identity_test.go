package main

import (
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
)
const aliceID="0123456789abcdef0123456789abcdef"
const bobID="fedcba9876543210fedcba9876543210"
const aliceToken="memos_pat_alice_test_token_123456"
const bobToken="memos_pat_bob_test_token_12345678"

func TestHAIdentityLinks(t *testing.T) {
 backend:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path!="/api/auth/me" {t.Errorf("unexpected path"); w.WriteHeader(404);return}
  switch r.Header.Get("Authorization"){
  case "Bearer "+aliceToken: w.Write([]byte(`{"user":{"name":"users/alice"}}`))
  case "Bearer "+bobToken: w.Write([]byte(`{"user":{"name":"users/bob"}}`))
  default:w.WriteHeader(401)
  }
 }))
 defer backend.Close()
 file:=filepath.Join(t.TempDir(),"identity.json")
 l,err:=openIdentityLinks(file,backend.URL);if err!=nil{t.Fatal(err)}
 user,err:=l.owner(aliceToken);if err!=nil||user!="users/alice"{t.Fatal("owner validation failed",err)}
 if _,err=l.owner("memos_pat_invalid_token_123");err==nil{t.Fatal("invalid token accepted")}
 if err=l.change(aliceID,&identityLink{user,aliceToken});err!=nil{t.Fatal(err)}
 if err=l.change(bobID,&identityLink{user,aliceToken});err==nil{t.Fatal("duplicate account accepted")}
 if err=l.change(bobID,&identityLink{"users/bob",bobToken});err!=nil{t.Fatal(err)}
 if err=l.change(aliceID,&identityLink{"users/bob",bobToken});err==nil{t.Fatal("silent account switch")}
 info,err:=os.Stat(file);if err!=nil||info.Mode().Perm()!=0600{t.Fatal("insecure credential file")}
 reloaded,err:=openIdentityLinks(file,backend.URL);if err!=nil{t.Fatal(err)}
 link,ok:=reloaded.get(aliceID);if !ok||link.Token!=aliceToken{t.Fatal("link did not persist")}
 req:=httptest.NewRequest(http.MethodGet,"/",nil);req.Header.Set("Authorization","Bearer "+bobToken);req.Header.Set("Cookie","memos_refresh=evil")
 linkedRequest(req,link)
 if req.Header.Get("Authorization")!="Bearer "+aliceToken || req.Header.Get("Cookie")!="" {t.Fatal("foreign credentials not replaced")}
 if err=reloaded.change(aliceID,nil);err!=nil{t.Fatal(err)}
 if _,ok=reloaded.get(aliceID);ok{t.Fatal("unlink failed")}
 if _,ok=reloaded.get(bobID);!ok{t.Fatal("unlinked wrong account")}
}
func TestIdentityIngressFailsClosed(t *testing.T){
 l,err:=openIdentityLinks(filepath.Join(t.TempDir(),"links"),"http://127.0.0.1");if err!=nil{t.Fatal(err)}
 handler:=ingressHandler(l)
 for _,tc:=range []struct{remote,id,path,method,site string;code int}{
  {"192.0.2.2:123",aliceID,"/","GET","",403},
  {"172.30.32.2:123","","/","GET","",403},
  {"172.30.32.2:123",aliceID,"/api/auth/me","GET","",403},
  {"172.30.32.2:123",aliceID,accountRoute,"POST","cross-site",403},
  {"172.30.32.2:123",aliceID,accountRoute,"POST","same-origin",403},
  {"172.30.32.2:123",aliceID,"/","GET","",303},
  {"172.30.32.2:123",aliceID,accountRoute,"GET","",200},
 }{
  r:=httptest.NewRequest(tc.method,tc.path,nil);r.RemoteAddr=tc.remote;r.Header.Set("X-Ingress-Path","/api/hassio_ingress/test")
  if tc.id!=""{r.Header.Set("X-Remote-User-Id",tc.id)}
  r.Header.Set("Sec-Fetch-Site",tc.site)
  w:=httptest.NewRecorder();handler.ServeHTTP(w,r)
  if w.Code!=tc.code{t.Errorf("%s %s: got %d want %d",tc.method,tc.path,w.Code,tc.code)}
 }
 c,err:=l.issue(aliceID);if err!=nil{t.Fatal(err)}
 if l.consume(bobID,c)||!l.consume(aliceID,c)||l.consume(aliceID,c){t.Fatal("challenge not bound to identity and single use")}
 r:=httptest.NewRequest("GET","/",nil);r.Header.Add("X-Remote-User-Id",aliceID);r.Header.Add("X-Remote-User-Id",bobID)
 if verifiedHAID(r)!=""{t.Fatal("ambiguous header accepted")}
 for _,p:=range []string{"/api/auth/signin","/api/auth/refresh","/memos.api.v1.AuthService/SignIn"} {if !sessionRoute(p){t.Fatal("allowed alternate session route",p)}}
 if strings.Contains(fileContents(l.file),aliceToken){t.Fatal("unexpected credential")}
}
func fileContents(p string) string {b,_:=os.ReadFile(p);return string(b)}
