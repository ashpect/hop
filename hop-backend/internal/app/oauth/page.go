package oauth

import (
	"html/template"
	"net/http"
)

// consentData drives the login+consent page. Fields carries the OAuth request
// params as hidden inputs so the POST re-submits them verbatim. Destination
// says where Approve sends the person (destination); RenewDays is the refresh
// token's lifetime in days, set by renderConsent so the page says what the code
// does.
type consentData struct {
	AppName     string
	Destination string
	Error       string
	Fields      map[string]string
	RenewDays   int
}

// consentTmpl is hop's authorization page. html/template auto-escapes every
// interpolation, which matters: the field values are attacker-controllable
// query params. Self-contained (inline CSS) so it needs no asset pipeline.
var consentTmpl = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Connect to hop</title>
<style>
  :root { color-scheme: light dark; }
  body { margin:0; min-height:100vh; display:flex; align-items:center; justify-content:center;
    background:#f5f1e8; color:#2b2620; font:15px/1.5 ui-serif, Georgia, serif; }
  .card { width:min(420px,92vw); background:#fffdf8; border:1px solid #e3dccb;
    border-radius:16px; padding:30px 30px 26px; box-shadow:0 10px 40px rgba(60,50,30,.08); }
  h1 { font-size:22px; margin:0 0 4px; }
  .sub { color:#7a7161; font-size:13.5px; margin:0 0 20px; }
  .app { font-weight:600; color:#2b2620; }
  label { display:block; font-size:12px; letter-spacing:.04em; text-transform:uppercase;
    color:#8a8069; margin:14px 0 5px; }
  input[type=text], input[type=password] { width:100%; box-sizing:border-box; padding:10px 12px;
    border:1px solid #d8d0bd; border-radius:9px; background:#fff; font:inherit; }
  .row { display:flex; gap:10px; margin-top:22px; }
  button { flex:1; padding:11px; border-radius:9px; border:1px solid #cfc6b0; font:inherit;
    font-weight:600; cursor:pointer; }
  .approve { background:#2b2620; color:#f5f1e8; border-color:#2b2620; }
  .deny { background:transparent; color:#6a6152; }
  .err { background:#fbe9e7; border:1px solid #f0c4bd; color:#a3392c; padding:9px 12px;
    border-radius:9px; font-size:13px; margin-bottom:6px; }
  .foot { margin-top:16px; font-size:12px; color:#9a917d; }
  @media (prefers-color-scheme: dark) {
    body { background:#171410; color:#e9e2d3; }
    .card { background:#201c16; border-color:#332d22; }
    .app,h1 { color:#f2ead9; } .sub,.foot { color:#9c927c; }
    input[type=text],input[type=password] { background:#171410; color:#e9e2d3; border-color:#3a3327; }
    .approve { background:#e9e2d3; color:#171410; border-color:#e9e2d3; }
  }
</style></head>
<body>
  <form class="card" method="post" action="/oauth/authorize">
    <h1>Connect to hop</h1>
    <p class="sub"><span class="app">{{.AppName}}</span> wants to act on your hop account —
      sending hops and reading your receivers' answers. Log in to approve.</p>
    <p class="sub">After you approve, hop sends you back to {{.Destination}}.</p>
    {{if .Error}}<div class="err">{{.Error}}</div>{{end}}
    <label for="u">hop username</label>
    <input id="u" name="username" type="text" autocomplete="username" autofocus required>
    <label for="p">password</label>
    <input id="p" name="password" type="password" autocomplete="current-password" required>
    {{range $k, $v := .Fields}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}
    <div class="row">
      <button class="approve" type="submit" name="action" value="approve">Approve</button>
      <button class="deny" type="submit" name="action" value="deny">Deny</button>
    </div>
    <p class="foot">If you approve, this app can act as you on hop for as long as it renews its
      access at least once every {{.RenewDays}} days. Hop has no way to take the access back,
      so approve only an app you trust.</p>
  </form>
</body></html>`))

// renderConsent writes the login+consent page with status.
func renderConsent(w http.ResponseWriter, status int, data consentData) {
	data.RenewDays = int(refreshTTL.Hours() / 24)
	noFraming(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = consentTmpl.Execute(w, data)
}

// renderError is the fatal page shown when the request can't be safely
// redirected back (bad client_id / redirect_uri — redirecting would be an
// open-redirect risk).
func renderError(w http.ResponseWriter, status int, msg string) {
	noFraming(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = errorTmpl.Execute(w, msg)
}

// noFraming keeps the page out of another site's frame: it takes a password
// and approves with a click. A server with no front door before it (a server
// of your own, docs/selfhost.md) has nothing else that says so.
func noFraming(w http.ResponseWriter) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
}

var errorTmpl = template.Must(template.New("err").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>hop — connection error</title>
<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
background:#f5f1e8;color:#2b2620;font:15px/1.5 ui-serif,Georgia,serif}
.c{width:min(420px,92vw);background:#fffdf8;border:1px solid #e3dccb;border-radius:16px;padding:30px}
h1{font-size:20px;margin:0 0 8px}p{color:#7a7161}
@media(prefers-color-scheme:dark){body{background:#171410;color:#e9e2d3}.c{background:#201c16;border-color:#332d22}p{color:#9c927c}}
</style></head><body><div class="c"><h1>Couldn't connect</h1><p>{{.}}</p></div></body></html>`))
