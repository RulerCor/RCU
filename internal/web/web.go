package web

import (
	"embed"
	"mime"
	"net/http"
	"path"
)

//go:embed static/*
var assets embed.FS

func Serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "GET required", 405)
		return
	}
	name := r.URL.Path
	if name == "/" {
		name = "/index.html"
	}
	b, err := assets.ReadFile("static" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	kind := mime.TypeByExtension(path.Ext(name))
	if path.Ext(name) == ".js" {
		kind = "text/javascript; charset=utf-8"
	}
	w.Header().Set("Content-Type", kind)
	if r.Method == "GET" {
		w.Write(b)
	}
}
