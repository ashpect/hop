package oauth

import (
	"html/template"
	"net/http"
)

// renderError is the fatal page shown when the request can't be safely
// redirected back (bad client_id / redirect_uri — redirecting would be an
// open-redirect risk).
func renderError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = errorTmpl.Execute(w, msg)
}

var errorTmpl = template.Must(template.New("err").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>hop — connection error</title>
<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
background:#f5f1e8;color:#2b2620;font:15px/1.5 ui-serif,Georgia,serif}
.c{width:min(420px,92vw);background:#fffdf8;border:1px solid #e3dccb;border-radius:16px;padding:30px}
h1{font-size:20px;margin:0 0 8px}p{color:#7a7161}
@media(prefers-color-scheme:dark){body{background:#171410;color:#e9e2d3}.c{background:#201c16;border-color:#332d22}p{color:#9c927c}}
</style></head><body><div class="c"><h1>Couldn't connect</h1><p>{{.}}</p></div></body></html>`))
