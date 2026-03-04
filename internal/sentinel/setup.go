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
    <link href="https://fonts.googleapis.com/css2?family=Jura:wght@400;600;700&family=Inter:wght@400;500;600&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet">
    <style>
        :root {
            --bg-body: #0a0e17; --bg-card: #111827; --border: #1e293b;
            --text-primary: #e2e8f0; --text-secondary: #94a3b8; --text-muted: #64748b;
            --accent: #3b82f6; --accent-hover: #2563eb;
            --color-up: #22c55e; --color-up-bg: rgba(34,197,94,.12);
            --color-down: #ef4444; --color-down-bg: rgba(239,68,68,.12);
            --radius-md: 8px; --sp-sm: 8px; --sp-md: 16px; --sp-lg: 24px;
        }
        *, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }
        body {
            font-family: 'Inter', system-ui, sans-serif;
            background: var(--bg-body); color: var(--text-primary);
            display: flex; justify-content: center; align-items: center; min-height: 100vh;
        }
        main { max-width: 480px; width: 100%%; padding: var(--sp-lg); }
        .logo {
            text-align: center; font-family: 'Jura', sans-serif;
            font-size: 1.75rem; font-weight: 700; letter-spacing: 2px;
            margin-bottom: var(--sp-sm);
        }
        h2 { text-align: center; font-family: 'Jura', sans-serif; font-weight: 600; margin-bottom: var(--sp-sm); }
        p { color: var(--text-secondary); text-align: center; margin-bottom: var(--sp-lg); font-size: 14px; }
        form {
            background: var(--bg-card); border: 1px solid var(--border);
            border-radius: var(--radius-md); padding: var(--sp-lg);
        }
        label { display: block; font-size: 13px; font-weight: 500; color: var(--text-secondary); margin-bottom: var(--sp-md); }
        input {
            display: block; width: 100%%; margin-top: 6px; padding: 10px 12px;
            background: var(--bg-body); border: 1px solid var(--border);
            border-radius: var(--radius-md); color: var(--text-primary);
            font-family: inherit; font-size: 14px; outline: none;
            transition: border-color .2s;
        }
        input:focus { border-color: var(--accent); }
        input[name="token"] { font-family: 'JetBrains Mono', monospace; font-size: 0.85rem; }
        button[type="submit"] {
            display: block; width: 100%%; padding: 10px; margin-top: var(--sp-md);
            background: var(--accent); color: #fff; border: none;
            border-radius: var(--radius-md); font-family: inherit;
            font-size: 14px; font-weight: 600; cursor: pointer;
            transition: background .2s;
        }
        button[type="submit"]:hover:not(:disabled) { background: var(--accent-hover); }
        button[type="submit"]:disabled { opacity: .6; cursor: not-allowed; }
        .status { margin-top: var(--sp-md); padding: var(--sp-md); border-radius: var(--radius-md); display: none; font-size: 14px; }
        .status.ok { background: var(--color-up-bg); color: var(--color-up); display: block; }
        .status.error { background: var(--color-down-bg); color: var(--color-down); display: block; }
        .spinner { display: inline-block; width: 16px; height: 16px; border: 2px solid rgba(255,255,255,.3); border-top-color: #fff; border-radius: 50%%; animation: spin .6s linear infinite; vertical-align: middle; margin-right: 6px; }
        @keyframes spin { to { transform: rotate(360deg); } }
    </style>
</head>
<body>
    <main>
        <div class="logo">&#x1f4e1; Vigil Sentinel</div>
        <h2>Setup</h2>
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
            btn.innerHTML = '<span class="spinner"></span>Registering...';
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
                    btn.textContent = 'Register';
                    btn.disabled = false;
                }
            } catch (err) {
                status.className = 'status error';
                status.textContent = err.message;
                btn.textContent = 'Register';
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
