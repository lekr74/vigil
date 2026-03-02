package sentinel

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

const setupHTML = `<!DOCTYPE html>
<html lang="en" data-theme="dark">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Vigil Sentinel Setup</title>
    <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/@picocss/pico@2/css/pico.min.css">
    <style>
        body { display: flex; justify-content: center; align-items: center; min-height: 100vh; }
        main { max-width: 480px; width: 100%%; padding: 2rem; }
        .logo { text-align: center; font-size: 2rem; margin-bottom: 1rem; }
        .status { margin-top: 1rem; padding: 1rem; border-radius: 8px; display: none; }
        .status.ok { background: #1a472a; color: #4ade80; display: block; }
        .status.error { background: #4a1a1a; color: #f87171; display: block; }
        input[name="token"] { font-family: monospace; font-size: 0.85rem; }
    </style>
</head>
<body>
    <main>
        <div class="logo">&#x1f4e1; Vigil Sentinel</div>
        <h2 style="text-align:center">Setup</h2>
        <p>Paste the token from the Vigil dashboard to register this sentinel.</p>
        <form id="setup-form">
            <label>Vigil Server URL
                <input type="url" name="url" required placeholder="https://vigil.example.com" value="%s">
            </label>
            <label>Sentinel Name
                <input type="text" name="name" required placeholder="e.g. paris-dc" value="%s">
            </label>
            <label>Token
                <input type="text" name="token" required placeholder="vigil_..." autofocus>
            </label>
            <button type="submit">Register</button>
        </form>
        <div class="status" id="status"></div>
    </main>
    <script>
        document.getElementById('setup-form').addEventListener('submit', async (e) => {
            e.preventDefault();
            const form = e.target;
            const btn = form.querySelector('button');
            const status = document.getElementById('status');
            btn.setAttribute('aria-busy', 'true');
            btn.disabled = true;
            status.className = 'status';
            status.style.display = 'none';
            try {
                const resp = await fetch('/setup', {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json'},
                    body: JSON.stringify({
                        url: form.url.value.trim(),
                        name: form.name.value.trim(),
                        token: form.token.value.trim()
                    })
                });
                const data = await resp.json();
                if (resp.ok) {
                    status.className = 'status ok';
                    status.textContent = data.message;
                    form.style.display = 'none';
                } else {
                    status.className = 'status error';
                    status.textContent = data.error;
                    btn.removeAttribute('aria-busy');
                    btn.disabled = false;
                }
            } catch (err) {
                status.className = 'status error';
                status.textContent = err.message;
                btn.removeAttribute('aria-busy');
                btn.disabled = false;
            }
        });
    </script>
</body>
</html>`

// RunSetup starts a temporary web server for sentinel registration.
// It blocks until the user submits a valid token or the context is cancelled.
// On success, it saves the config to configPath and returns the updated config.
func RunSetup(ctx context.Context, configPath string, cfg *Config, listenAddr string) (*Config, error) {
	doneCh := make(chan *Config, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, setupHTML, cfg.Vigil.URL, cfg.Sentinel.Name)
	})

	mux.HandleFunc("POST /setup", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URL   string `json:"url"`
			Name  string `json:"name"`
			Token string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeSetupError(w, http.StatusBadRequest, "invalid JSON")
			return
		}

		if body.URL == "" || body.Name == "" || body.Token == "" {
			writeSetupError(w, http.StatusBadRequest, "all fields are required")
			return
		}

		if !strings.HasPrefix(body.Token, "vigil_") {
			writeSetupError(w, http.StatusBadRequest, "token must start with vigil_")
			return
		}

		// Validate by trying to fetch config from Vigil
		client := NewClient(body.URL, body.Token)
		_, err := client.FetchConfig(body.Name)
		if err != nil {
			writeSetupError(w, http.StatusBadRequest, "registration failed: "+err.Error())
			return
		}

		// Save config
		cfg.Vigil.URL = body.URL
		cfg.Vigil.Token = body.Token
		cfg.Sentinel.Name = body.Name

		if err := SaveConfig(configPath, cfg); err != nil {
			writeSetupError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"message": "Sentinel registered successfully. Starting in 3 seconds...",
		})

		// Signal success after a short delay (let the response reach the browser)
		go func() {
			time.Sleep(2 * time.Second)
			doneCh <- cfg
		}()
	})

	server := &http.Server{
		Handler: mux,
	}

	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("setup: listen %s: %w", listenAddr, err)
	}

	go func() {
		slog.Info("setup: web server started — open this URL in your browser and paste the token from Vigil", "url", "http://"+listenAddr)
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case newCfg := <-doneCh:
		slog.Info("setup: registration complete, shutting down setup server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
		return newCfg, nil
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		server.Shutdown(context.Background())
		return nil, ctx.Err()
	}
}

func writeSetupError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
