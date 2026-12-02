package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed web/index.html
var homepage []byte

const (
	maxBody   = 20 << 20
	httpPort  = 18880
	httpsPort = 18881
)

var routes = map[string]string{
	"/cgi-bin/gettoken":     http.MethodGet,
	"/cgi-bin/message/send": http.MethodPost,
	"/cgi-bin/menu/create":  http.MethodPost,
	"/cgi-bin/media/upload": http.MethodPost,
	"/cgi-bin/media/get":    http.MethodGet,
}

type proxyApp struct {
	proxy    *httputil.ReverseProxy
	upstream atomic.Pointer[string]
	mu       sync.Mutex
	window   int64
	counts   map[string]int
}

func (app *proxyApp) allow(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}

	app.mu.Lock()
	defer app.mu.Unlock()
	now := time.Now().Unix()
	if now != app.window {
		app.window = now
		app.counts = make(map[string]int)
	}
	if app.counts[host] >= 10 || (app.counts[host] == 0 && len(app.counts) >= 4096) {
		return false
	}
	app.counts[host]++
	return true
}

type responseLog struct {
	http.ResponseWriter
	status int
}

func (w *responseLog) WriteHeader(status int) {
	if status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseLog) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (app *proxyApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.EscapedPath() {
	case "/":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Wxproxy-Upstream", *app.upstream.Load())
		w.Header().Set("Content-Length", fmt.Sprint(len(homepage)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(homepage)
		}
		return
	}

	method, ok := routes[r.URL.EscapedPath()]
	if !ok {
		http.NotFound(w, r)
		return
	}

	requestID := rand.Text()
	w.Header().Set("X-Wxproxy-Request-Id", requestID)
	record := &responseLog{ResponseWriter: w, status: http.StatusOK}
	began := time.Now()
	defer func() {
		log.Printf("id=%s path=%s status=%d duration=%s",
			requestID, r.URL.Path, record.status, time.Since(began).Round(time.Millisecond))
	}()

	if r.Method != method {
		w.Header().Set("Allow", method)
		http.Error(record, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !app.allow(r.RemoteAddr) {
		w.Header().Set("Retry-After", "1")
		http.Error(record, "too many requests", http.StatusTooManyRequests)
		return
	}
	if r.ContentLength > maxBody {
		http.Error(record, "request too large", http.StatusRequestEntityTooLarge)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	app.proxy.ServeHTTP(record, r.WithContext(ctx))
}

func (app *proxyApp) checkUpstream(ctx context.Context, endpoint string, client *http.Client) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, endpoint, nil)
		status := "unreachable"
		if err == nil {
			res, err := client.Do(req)
			if err == nil {
				res.Body.Close()
				status = "reachable"
			}
		}
		app.upstream.Store(&status)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func main() {
	target := &url.URL{Scheme: "https", Host: "qyapi.weixin.qq.com"}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = 20 * time.Second

	app := &proxyApp{
		proxy: &httputil.ReverseProxy{
			Transport: transport,
			ErrorLog:  log.New(io.Discard, "", 0),
			Rewrite: func(req *httputil.ProxyRequest) {
				req.SetURL(target)
				req.Out.Header.Del("Cookie")
				req.Out.Header.Del("Authorization")
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				var tooLarge *http.MaxBytesError
				var netErr net.Error
				switch {
				case errors.As(err, &tooLarge):
					http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
				case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
					http.Error(w, "upstream timed out", http.StatusGatewayTimeout)
				default:
					http.Error(w, "upstream unavailable", http.StatusBadGateway)
				}
			},
		},
	}
	pending := "checking"
	app.upstream.Store(&pending)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go app.checkUpstream(ctx, target.String(), &http.Client{
		Transport:     transport,
		Timeout:       5 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	})

	if err := serve(ctx, app); err != nil {
		log.Fatal(err)
	}
}

func loadCertificate() (tls.Certificate, error) {
	dir := os.Getenv("WXPROXY_CERT_DIR")
	if dir != "" {
		return tls.LoadX509KeyPair(filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem"))
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	serial.Add(serial, big.NewInt(1))
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "wxproxy"},
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	log.Print("using a generated self-signed HTTPS certificate")
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func serve(ctx context.Context, app http.Handler) error {
	httpOnly := os.Getenv("WXPROXY_HTTP_ONLY")
	if httpOnly != "" && httpOnly != "true" && httpOnly != "false" {
		return errors.New("WXPROXY_HTTP_ONLY must be true or false")
	}
	newServer := func(port int) *http.Server {
		return &http.Server{
			Addr:              ":" + strconv.Itoa(port),
			Handler:           app,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      45 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    32 << 10,
			ErrorLog:          log.New(io.Discard, "", 0),
		}
	}

	plain := newServer(httpPort)
	httpListener, err := net.Listen("tcp", plain.Addr)
	if err != nil {
		return fmt.Errorf("listen on HTTP %s: %w", plain.Addr, err)
	}
	defer httpListener.Close()

	servers := []*http.Server{plain}
	failures := make(chan error, 2)
	if httpOnly != "true" {
		cert, err := loadCertificate()
		if err != nil {
			return fmt.Errorf("load HTTPS certificate: %w", err)
		}
		secure := newServer(httpsPort)
		secure.TLSConfig = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		}
		httpsListener, err := net.Listen("tcp", secure.Addr)
		if err != nil {
			return fmt.Errorf("listen on HTTPS %s: %w", secure.Addr, err)
		}
		defer httpsListener.Close()
		servers = append(servers, secure)
		go func() { failures <- secure.ServeTLS(httpsListener, "", "") }()
		log.Printf("wxproxy listening on HTTPS %s", secure.Addr)
	}

	go func() { failures <- plain.Serve(httpListener) }()
	log.Printf("wxproxy listening on HTTP %s", plain.Addr)

	select {
	case <-ctx.Done():
	case err = <-failures:
	}

	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var group sync.WaitGroup
	for _, server := range servers {
		group.Add(1)
		go func() {
			defer group.Done()
			if server.Shutdown(shutdown) != nil {
				_ = server.Close()
			}
		}()
	}
	group.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
