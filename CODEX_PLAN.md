# Refactor: Dynamic Plugin Type Selection

## Problem

Plugin types are hardcoded in 3 HTML templates and 2 JS objects. Adding a new plugin (like SOCKS5) requires touching 5+ files in the frontend. The backend already has `GET /api/v1/active-checks/plugins` that returns all registered plugins dynamically — the frontend doesn't use it to build the `<select>` dropdowns.

## Current State (what's broken)

### Hardcoded `<select>` dropdowns in 3 templates:

1. **`internal/api/templates/active_checks.html`** — 2 selects:
   - Lines 18-32: Filter panel (`<select name="plugin_type">` with `{{if eq $filter.plugin_type ...}}selected{{end}}`)
   - Lines 117-130: Create check dialog (`<select name="plugin_type" required data-action="plugin-type-change">`)

2. **`internal/api/templates/host_detail.html`** — 1 select:
   - Lines 501-513: Create check from host dialog (`<select name="plugin_type" required data-action="plugin-type-change">`)

### Hardcoded JS maps in `internal/api/static/app.js`:

3. **`_pluginPlaceholders`** (line ~638): maps plugin type → target placeholder text
4. **`_pluginConditionHints`** (line ~653): maps plugin type → condition hint text
5. **`ensurePluginDefaults`** fallback (line ~673): hardcoded defaults for http/tcp/ping/dns/tls

### What works correctly:

- `GET /api/v1/active-checks/plugins` returns all registered plugins with `type` and `default_config`
- `_pluginDefaults` is populated dynamically via this API call (in `ensurePluginDefaults()`)
- `onPluginTypeChange()` correctly updates target placeholder, config, and condition hint from these maps

## Solution

### Step 1: Extend the Plugin interface (Go backend)

Add two optional metadata methods to the `Plugin` interface or (preferred, to avoid breaking the interface) extend `ListPlugins` to include placeholder and condition hint in the API response.

**Preferred approach**: Add a `PluginMeta` struct and a `Meta()` method on each plugin. This avoids hardcoding ANYTHING in the frontend.

In `internal/activechecks/plugin.go`, add:

```go
type PluginMeta struct {
    DisplayName   string `json:"display_name"`    // "HTTP", "SOCKS5 Proxy", "Ping (IPv4)"
    Placeholder   string `json:"placeholder"`     // target field placeholder
    ConditionHint string `json:"condition_hint"`  // condition field placeholder
}
```

**Option A (clean, breaking interface change)**: Add `Meta() PluginMeta` to the `Plugin` interface. Every plugin must implement it.

**Option B (non-breaking, recommended)**: Define a separate optional interface:

```go
type PluginWithMeta interface {
    Meta() PluginMeta
}
```

In `ListPlugins` handler, type-assert to `PluginWithMeta` and include the meta if available. Plugins that don't implement it get a sensible default (display_name = type, empty placeholder/hint).

### Step 2: Add Meta() to all existing plugins

Each plugin file (`http.go`, `tcp.go`, `ping.go`, `dns.go`, `tls.go`, `exchange.go`, `socks5.go`) gets a `Meta()` method. Examples:

```go
// http.go
func (p *HTTPPlugin) Meta() activechecks.PluginMeta {
    suffix := ""
    if p.ipVersion == "4" { suffix = " (IPv4)" }
    if p.ipVersion == "6" { suffix = " (IPv6)" }
    return activechecks.PluginMeta{
        DisplayName:   "HTTP" + suffix,
        Placeholder:   "https://example.com/health",
        ConditionHint: "Status == 200 && ResponseTime < 500",
    }
}

// socks5.go
func (p *SOCKS5Plugin) Meta() activechecks.PluginMeta {
    return activechecks.PluginMeta{
        DisplayName:   "SOCKS5 Proxy",
        Placeholder:   "host:port (e.g. 154.41.95.130:30052)",
        ConditionHint: "Connected == true && ResponseTime < 5000",
    }
}

// ping.go
func (p *PingPlugin) Meta() activechecks.PluginMeta {
    suffix := ""
    if p.ipVersion == "4" { suffix = " (IPv4)" }
    if p.ipVersion == "6" { suffix = " (IPv6)" }
    return activechecks.PluginMeta{
        DisplayName:   "Ping" + suffix,
        Placeholder:   "hostname or IP",
        ConditionHint: "PacketLoss == 0 && Latency < 50",
    }
}
```

Do the same for tcp, dns, tls, exchange — copy values from the current `_pluginPlaceholders` and `_pluginConditionHints` in `app.js`.

### Step 3: Update `ListPlugins` API handler

In `internal/api/handlers_active_checks.go`, update `ListPlugins` to include meta:

```go
func (s *Server) ListPlugins(w http.ResponseWriter, r *http.Request) {
    pluginTypes := activechecks.List()
    result := make([]map[string]any, 0, len(pluginTypes))
    for _, pt := range pluginTypes {
        p, _ := activechecks.Get(pt)
        entry := map[string]any{
            "type":           pt,
            "default_config": json.RawMessage(p.DefaultConfig()),
        }
        if pm, ok := p.(activechecks.PluginWithMeta); ok {
            meta := pm.Meta()
            entry["display_name"] = meta.DisplayName
            entry["placeholder"] = meta.Placeholder
            entry["condition_hint"] = meta.ConditionHint
        } else {
            entry["display_name"] = pt
        }
        result = append(result, entry)
    }
    writeJSON(w, http.StatusOK, result)
}
```

### Step 4: Refactor JavaScript (`app.js`)

Replace the hardcoded maps with a single function that fetches from the API and caches:

```js
// Replace _pluginPlaceholders, _pluginConditionHints, and _pluginDefaults with:
let _pluginRegistry = null; // cached API response

async function getPluginRegistry() {
    if (_pluginRegistry) return _pluginRegistry;
    try {
        const plugins = await apiCall('GET', '/api/v1/active-checks/plugins');
        _pluginRegistry = {};
        for (const p of plugins) {
            _pluginRegistry[p.type] = {
                displayName:   p.display_name || p.type,
                placeholder:   p.placeholder || '',
                conditionHint: p.condition_hint || '',
                defaultConfig: JSON.stringify(p.default_config, null, 2),
            };
        }
    } catch (e) {
        // Fallback — return empty, selects will show type as-is
        _pluginRegistry = {};
    }
    return _pluginRegistry;
}
```

Update `onPluginTypeChange`:

```js
async function onPluginTypeChange(select) {
    const form = select.closest('form');
    const pluginType = select.value;
    const registry = await getPluginRegistry();
    const meta = registry[pluginType] || {};
    
    const targetInput = form.querySelector('[name="target"]');
    if (targetInput) targetInput.placeholder = meta.placeholder || '';
    
    const configArea = form.querySelector('[name="config"]');
    if (configArea) configArea.value = meta.defaultConfig || '{}';
    
    const condArea = form.querySelector('[name="conditions"]');
    if (condArea) condArea.placeholder = meta.conditionHint || '';
}
```

Delete `_pluginDefaults`, `_pluginPlaceholders`, `_pluginConditionHints`, and `ensurePluginDefaults`.

### Step 5: Dynamic `<select>` population

Add a JS function to populate any plugin type `<select>` from the API:

```js
async function populatePluginSelect(selectElement, selectedValue) {
    const registry = await getPluginRegistry();
    selectElement.innerHTML = '';
    
    // If this is a filter select (not required), add "All" option
    if (!selectElement.required) {
        const opt = document.createElement('option');
        opt.value = '';
        opt.textContent = 'All plugins';
        selectElement.appendChild(opt);
    }
    
    for (const [type, meta] of Object.entries(registry)) {
        const opt = document.createElement('option');
        opt.value = type;
        opt.textContent = meta.displayName;
        if (type === selectedValue) opt.selected = true;
        selectElement.appendChild(opt);
    }
}
```

### Step 6: Update HTML templates

**In all 3 templates**, replace the hardcoded `<option>` lists with an empty `<select>` that gets populated on page load:

For **active_checks.html** filter panel:
```html
<select name="plugin_type" data-selected="{{$filter.plugin_type}}" data-populate="plugin-select">
    <option value="">All plugins</option>
    <!-- populated by JS -->
</select>
```

For **active_checks.html** create dialog and **host_detail.html** create dialog:
```html
<select name="plugin_type" required data-action="plugin-type-change" data-populate="plugin-select">
    <!-- populated by JS -->
</select>
```

Then in `app.js`, on DOMContentLoaded (or wherever existing init runs):

```js
document.addEventListener('DOMContentLoaded', async () => {
    const selects = document.querySelectorAll('[data-populate="plugin-select"]');
    for (const sel of selects) {
        await populatePluginSelect(sel, sel.dataset.selected || '');
    }
});
```

### Step 7: Pass selected filter value from Go template

The filter panel needs to know the currently selected value for server-side rendering. Use a `data-selected` attribute (shown above). The Go template already has `$filter.plugin_type` available — just pass it as a data attribute instead of using `{{if eq}}` on each option.

## Files to modify

| File | Change |
|------|--------|
| `internal/activechecks/plugin.go` | Add `PluginMeta` struct and `PluginWithMeta` interface |
| `internal/activechecks/plugins/http.go` | Add `Meta()` method |
| `internal/activechecks/plugins/tcp.go` | Add `Meta()` method |
| `internal/activechecks/plugins/ping.go` | Add `Meta()` method |
| `internal/activechecks/plugins/dns.go` | Add `Meta()` method |
| `internal/activechecks/plugins/tls.go` | Add `Meta()` method |
| `internal/activechecks/plugins/exchange.go` | Add `Meta()` method |
| `internal/activechecks/plugins/socks5.go` | Add `Meta()` method |
| `internal/api/handlers_active_checks.go` | Update `ListPlugins` to include meta |
| `internal/api/static/app.js` | Replace hardcoded maps with dynamic fetch, add `populatePluginSelect` |
| `internal/api/templates/active_checks.html` | Remove hardcoded `<option>` lists, use `data-populate` |
| `internal/api/templates/host_detail.html` | Remove hardcoded `<option>` lists, use `data-populate` |

## Validation checklist

1. `go vet ./...` passes
2. `go test ./...` passes
3. `go build ./cmd/vigil/` compiles
4. In the UI: active checks page shows all plugin types in filter AND create dialogs
5. In the UI: host detail page shows all plugin types in the create check dialog
6. Adding a new plugin in the future requires ZERO frontend changes — only the Go plugin file with its `Meta()` method
