package main

import (
 "crypto/rand"
 "crypto/subtle"
 "encoding/base64"
 "encoding/json"
 "errors"
 "html/template"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "sync"
 "time"
)

const accountRoute = "/__ha/account"
const identityFile = "/data/ha-memos-identities.json"
var haIDPattern = regexp.MustCompile("^[a-f0-9]{32}$")

type identityLink struct {
 User string `json:"user"`
 Token string `json:"token"`
}
type challenge struct {
 value string
 expiry time.Time
}
type identityLinks struct {
 mu sync.Mutex
 file string
 links map[string]identityLink
 challenges map[string]challenge
 backend string
 client *http.Client
}

func openIdentityLinks(file, backend string) (*identityLinks, error) {
 l := &identityLinks{file:file, backend:backend, links:map[string]identityLink{}, challenges:map[string]challenge{},
  client:&http.Client{Timeout:10*time.Second, CheckRedirect:func(*http.Request, []*http.Request) error {return http.ErrUseLastResponse}}}
 data, err := os.ReadFile(file)
 if err != nil && !errors.Is(err, os.ErrNotExist) {return nil, err}
 if err == nil {
  if err = json.Unmarshal(data, &l.links); err != nil || l.links == nil {return nil, errors.New("invalid HA identity links")}
  for id, link := range l.links {
   if !haIDPattern.MatchString(id) || !strings.HasPrefix(link.User,"users/") || !validPAT(link.Token) {return nil, errors.New("invalid HA identity link")}
  }
 }
 return l, nil
}

func loadIdentityMode() (*identityLinks, error) {
 data, err := os.ReadFile("/data/options.json")
 if errors.Is(err, os.ErrNotExist) {return nil,nil}
 if err != nil {return nil,err}
 var opts struct { Enabled bool `json:"ha_identity"` }
 if err = json.Unmarshal(data,&opts); err != nil {return nil,err}
 if !opts.Enabled {return nil,nil}
 return openIdentityLinks(identityFile,backendURL)
}

func validPAT(token string) bool {
 return strings.HasPrefix(token,"memos_pat_") && len(token)>20 && len(token)<512 &&
  !strings.ContainsAny(token," \r\n\t")
}

// Never trust a browser-supplied username. Supervisor authenticates the user
// ID and the ingress listener separately verifies the Supervisor source IP.
func verifiedHAID(r *http.Request) string {
 values := r.Header.Values("X-Remote-User-Id")
 if len(values)!=1 || !haIDPattern.MatchString(values[0]) {return ""}
 return values[0]
}

func (l *identityLinks) get(id string) (identityLink,bool) {
 l.mu.Lock(); defer l.mu.Unlock()
 link, ok := l.links[id]; return link,ok
}
func (l *identityLinks) save(next map[string]identityLink) error {
 // Called under lock. Preserve prior mapping on write failure.
 b, err := json.Marshal(next); if err != nil {return err}
 f, err := os.CreateTemp(filepath.Dir(l.file),".ha-memos-identities-")
 if err != nil {return err}
 defer os.Remove(f.Name())
 if _,err=f.Write(b); err!=nil {f.Close();return err}
 if err=f.Sync(); err!=nil {f.Close();return err}
 if err=f.Close(); err!=nil {return err}
 if err=os.Rename(f.Name(),l.file); err!=nil {return err}
 l.links=next
 return nil
}
func (l *identityLinks) change(id string, link *identityLink) error {
 l.mu.Lock(); defer l.mu.Unlock()
 next:=make(map[string]identityLink,len(l.links)+1)
 for k,v:=range l.links { next[k]=v }
 if link==nil {delete(next,id)} else {
  if _,ok:=next[id];ok {return errors.New("already linked; unlink first")}
  for _,v:=range next {if v.User==link.User || v.Token==link.Token {return errors.New("Memos account already linked")}}
  next[id]=*link
 }
 return l.save(next)
}
func (l *identityLinks) issue(id string) (string,error) {
 var bytes [32]byte
 if _,err:=rand.Read(bytes[:]);err!=nil{return "",err}
 value:=base64.RawURLEncoding.EncodeToString(bytes[:])
 l.mu.Lock();defer l.mu.Unlock()
 now:=time.Now()
 for key,c:=range l.challenges {if c.expiry.Before(now){delete(l.challenges,key)}}
 if len(l.challenges)>=1024 {return "",errors.New("too many pending requests")}
 l.challenges[id]=challenge{value,now.Add(5*time.Minute)}
 return value,nil
}
func (l *identityLinks) consume(id,value string) bool {
 l.mu.Lock();defer l.mu.Unlock()
 c,ok:=l.challenges[id]
 if !ok || time.Now().After(c.expiry) || subtle.ConstantTimeCompare([]byte(c.value),[]byte(value))!=1 {return false}
 delete(l.challenges,id);return true
}
func (l *identityLinks) owner(token string) (string,error) {
 if !validPAT(token){return "",errors.New("invalid token")}
 req,err:=http.NewRequest(http.MethodGet,l.backend+"/api/auth/me",nil)
 if err!=nil{return "",err}
 req.Header.Set("Authorization","Bearer "+token)
 resp,err:=l.client.Do(req);if err!=nil{return "",err}
 defer resp.Body.Close()
 if resp.StatusCode!=http.StatusOK {return "",errors.New("Memos rejected the token")}
 var response struct {User struct {Name string `json:"name"`} `json:"user"`}
 if err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&response);err!=nil || !strings.HasPrefix(response.User.Name,"users/"){return "",errors.New("Memos identity unavailable")}
 return response.User.Name,nil
}

var accountTemplate = template.Must(template.New("account").Parse(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Memos · Home Assistant</title><style>body{font:16px system-ui,sans-serif;max-width:38rem;margin:3rem auto;padding:1rem;color:CanvasText;background:Canvas}input,button{font:inherit;padding:.6rem;margin:.5rem 0}input{width:95%}button{cursor:pointer}a{color:LinkText}</style></head><body><h1>Memos · Home Assistant</h1>{{if .Error}}<p role="alert">{{.Error}}</p>{{end}}{{if .User}}<p>Linked Memos account: <strong>{{.User}}</strong></p><p><a href="{{.Root}}">Return to Memos</a></p><p>Unlinking does not delete your Memos account or notes. Revoke the dedicated access token in Memos settings if you no longer need it.</p><form method="post" action="{{.Action}}"><input type="hidden" name="nonce" value="{{.Nonce}}"><button name="operation" value="unlink">Unlink this account</button></form>{{else}}<p>Link your existing Memos account once. In the standalone Memos UI, create an individual personal access token in Settings. Paste it here (not in chat). Home Assistant will identify you on every subsequent visit.</p><form method="post" action="{{.Action}}"><input type="hidden" name="nonce" value="{{.Nonce}}"><label for="token">Memos personal access token</label><input id="token" type="password" name="token" required autocomplete="off"><button name="operation" value="link">Link my account</button></form>{{end}}</body></html>`))

func (l *identityLinks) account(w http.ResponseWriter,r *http.Request,prefix,id string) {
 msg:=""
 if r.Method==http.MethodPost {
  r.Body=http.MaxBytesReader(w,r.Body,4096)
  if err:=r.ParseForm();err!=nil || !l.consume(id,r.PostForm.Get("nonce")) {http.Error(w,"Invalid or expired link request",http.StatusForbidden);return}
  switch r.PostForm.Get("operation") {
  case "link":
   token:=strings.TrimSpace(r.PostForm.Get("token"))
   user,err:=l.owner(token)
   if err!=nil {msg="Memos could not validate this access token."} else if err=l.change(id,&identityLink{User:user,Token:token});err!=nil{msg="Unable to link this account. Check whether it is already linked."} else {http.Redirect(w,r,prefix+"/",http.StatusSeeOther);return}
  case "unlink":
   if err:=l.change(id,nil);err!=nil {msg="Could not unlink account."} else {http.Redirect(w,r,prefix+accountRoute,http.StatusSeeOther);return}
  default: http.Error(w,"Invalid operation",http.StatusBadRequest);return
  }
 } else if r.Method!=http.MethodGet {http.Error(w,"Method not allowed",http.StatusMethodNotAllowed);return}
 nonce,err:=l.issue(id)
 if err!=nil{http.Error(w,"Account linking unavailable",http.StatusServiceUnavailable);return}
 link,_:=l.get(id)
 w.Header().Set("Content-Type","text/html; charset=utf-8")
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Referrer-Policy","no-referrer")
 w.Header().Set("Content-Security-Policy","default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'self'; base-uri 'none'")
 _=accountTemplate.Execute(w,struct{Error,User,Root,Action,Nonce string}{msg,link.User,prefix+"/",prefix+accountRoute,nonce})
}

// Browser credentials are deliberately replaced on every request, including
// old Memos cookies and any attacker-supplied bearer token.
func linkedRequest(r *http.Request,link identityLink) {
 r.Header.Del("Cookie")
 r.Header.Del("Authorization")
 r.Header.Set("Authorization","Bearer "+link.Token)
}
func unsafeMethod(method string) bool {
 return method!=http.MethodGet && method!=http.MethodHead && method!=http.MethodOptions
}
func sessionRoute(p string) bool {
 switch p {
 case "/api/auth/signin","/api/auth/refresh","/api/auth/signout",
 "/memos.api.AuthService/SignIn","/memos.api.AuthService/RefreshToken","/memos.api.AuthService/SignOut":
  return true
 }
 // Also cover older versioned Connect service names.
 return strings.HasSuffix(p,".AuthService/SignIn") || strings.HasSuffix(p,".AuthService/RefreshToken") || strings.HasSuffix(p,".AuthService/SignOut")
}
