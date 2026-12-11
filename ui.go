package main

import (
	"embed"
	"net/http"
)

//go:embed web/*
var assets embed.FS

func serveAsset(w http.ResponseWriter, r *http.Request) bool {
	var name, mime string
	switch r.URL.Path {
	case "/":
		name, mime = "index.html", "text/html; charset=utf-8"
	case "/app.js":
		name, mime = "app.js", "text/javascript; charset=utf-8"
	case "/admin.js":
		name, mime = "admin.js", "text/javascript; charset=utf-8"
	case "/style.css":
		name, mime = "style.css", "text/css; charset=utf-8"
	default:
		return false
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, errMethod)
		return true
	}
	b, err := assets.ReadFile("web/" + name)
	if err != nil {
		writeError(w, err)
		return true
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", mime)
	if r.Method == "GET" {
		_, _ = w.Write(b)
	}
	return true
}
