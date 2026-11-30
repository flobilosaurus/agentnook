package e2e

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// Simulate the browser callback without contacting OpenAI or using credentials.
func (f realVMFixture) testPiPortBinding(t *testing.T, mode string) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := f.command(context.Background(), "--agent", "pi", "--profile", "smoke", "--network", mode, "--port", port+":1455", "--env", "PI_OAUTH_CALLBACK_HOST", "--", "--offline", "--no-session")
	cmd.Env = append(cmd.Env, "PI_OAUTH_CALLBACK_HOST=0.0.0.0")
	pi := startTestTerminal(t, cmd)
	pi.expect(t, 90*time.Second, `Pi can explain its own features`)

	// Watch reports the configured mapping even before the guest starts listening.
	watch := startTestTerminal(t, f.command(context.Background(), "watch"))
	watch.expect(t, 8*time.Second, `Port bindings +localhost:`+port+` → guest:1455 \(TCP\)`)
	watch.send(t, "q")
	watch.wait(t)

	// Split output markers so echoed input cannot satisfy the waits.
	const server = `!node -e 'const s=require("node:http").createServer((req,res)=>{res.end(req.url);s.close(()=>console.log("callback " + "server stopped"))});s.listen(1455,process.env.PI_OAUTH_CALLBACK_HOST,()=>console.log("callback " + "server ready"))'`
	pi.send(t, server+"\r")
	pi.expect(t, 10*time.Second, `callback server ready`)

	const path = "/auth/callback?code=synthetic"
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Get("http://" + addr + path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || string(body) != path {
		t.Fatalf("unexpected guest response: %s %q (%v)", res.Status, body, err)
	}

	pi.expect(t, 5*time.Second, `callback server stopped`)
	pi.send(t, "/quit\r")
	pi.wait(t)
	listener, err = net.Listen("tcp4", addr)
	if err != nil {
		t.Fatalf("port still bound after VM exit: %v", err)
	}
	_ = listener.Close()
}
