// Command devserver serves the Go/wasm spike over HTTP with correct wasm MIME.
package main

import (
	"flag"
	"log"
	"net/http"
	"path/filepath"
	"strings"
)

func main() {
	addr := flag.String("addr", ":4174", "listen address")
	root := flag.String("root", "cmd/foldfly/web", "static root")
	flag.Parse()
	abs, err := filepath.Abs(*root)
	if err != nil {
		log.Fatal(err)
	}
	fs := http.FileServer(http.Dir(abs))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasSuffix(strings.ToLower(p), ".wasm") {
			w.Header().Set("Content-Type", "application/wasm")
		}
		if strings.HasSuffix(strings.ToLower(p), ".js") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		fs.ServeHTTP(w, r)
	})
	log.Printf("foldfly devserver: http://localhost%s (root=%s)", *addr, abs)
	log.Fatal(http.ListenAndServe(*addr, handler))
}
