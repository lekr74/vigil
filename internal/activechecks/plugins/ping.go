package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

type PingConfig struct {
	Count int `json:"count"`
}

type PingPlugin struct {
	ipVersion string // "", "4", or "6"
}

func NewPingPlugin() *PingPlugin  { return &PingPlugin{} }
func NewPing4Plugin() *PingPlugin { return &PingPlugin{ipVersion: "4"} }
func NewPing6Plugin() *PingPlugin { return &PingPlugin{ipVersion: "6"} }

func (p *PingPlugin) Type() string {
	if p.ipVersion != "" {
		return "ping" + p.ipVersion
	}
	return "ping"
}

const maxPingCount = 100

func (p *PingPlugin) Validate(config json.RawMessage) error {
	if len(config) == 0 {
		return nil
	}
	var cfg PingConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return fmt.Errorf("invalid Ping config: %w", err)
	}
	if cfg.Count < 0 || cfg.Count > maxPingCount {
		return fmt.Errorf("count must be between 0 and %d", maxPingCount)
	}
	return nil
}

func (p *PingPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"count":4}`)
}

func (p *PingPlugin) Meta() activechecks.PluginMeta {
	displayName := "Ping"
	placeholder := "hostname or IP"
	if p.ipVersion != "" {
		displayName += " (IPv" + p.ipVersion + ")"
		if p.ipVersion == "4" {
			placeholder = "hostname or IPv4 address"
		} else if p.ipVersion == "6" {
			placeholder = "hostname or IPv6 address"
		}
	}
	return activechecks.PluginMeta{
		DisplayName:   displayName,
		Placeholder:   placeholder,
		ConditionHint: "PacketLoss == 0 && Latency < 50",
	}
}

func (p *PingPlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	if err := activechecks.IsAllowedTarget(target); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	var cfg PingConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid Ping config: %w", err)
		}
	}
	if cfg.Count <= 0 {
		cfg.Count = 4
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	// fping -C <count> -q -p 200 <target>
	// Output on stderr: "target : rtt1 rtt2 rtt3" (- for lost packets)
	args := []string{"-C", strconv.Itoa(cfg.Count), "-q", "-p", "200"}
	if p.ipVersion != "" {
		args = append(args, "-"+p.ipVersion)
	}
	args = append(args, target)
	cmd := exec.CommandContext(ctx, "fping", args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	start := time.Now()
	err := cmd.Run()
	totalDuration := time.Since(start)

	// Parse fping output (always on stderr)
	output := strings.TrimSpace(stderr.String())

	// Parse only a complete packet summary, never diagnostic words or the
	// colons inside an IPv6 address as packet losses.
	sent, recv, totalRtt := parsePingSummary(output)

	var packetLoss float64
	var avgLatency int
	if sent > 0 {
		packetLoss = float64(sent-recv) / float64(sent) * 100
	} else {
		packetLoss = 100
	}
	if recv > 0 {
		avgMs := totalRtt / float64(recv)
		avgLatency = int(avgMs)
		result.Latency = time.Duration(avgMs*1000) * time.Microsecond
	}

	result.Details["PacketLoss"] = packetLoss
	result.Details["Latency"] = avgLatency
	result.Details["ResponseTime"] = avgLatency
	result.Details["TotalDuration"] = int(totalDuration.Milliseconds())
	result.Details["PacketsSent"] = sent
	result.Details["PacketsRecv"] = recv

	// A cancelled process may have printed partial successes. It did not finish
	// the requested check, so it must not become UP based on those samples.
	if ctx.Err() != nil {
		result.Status = activechecks.StatusDown
		result.Error = ctx.Err()
		result.Message = fmt.Sprintf("fping interrupted: %v", ctx.Err())
		return result, nil
	}

	if err != nil {
		if execErr, ok := err.(*exec.Error); ok {
			result.Status = activechecks.StatusDown
			result.Message = fmt.Sprintf("fping not found: %v", execErr)
			result.Error = err
			return result, nil
		}
		// Exit 1 with a valid summary denotes packet loss. Other exit codes
		// denote invocation/resolution/system errors, not an unreachable host.
		exitErr, exited := err.(*exec.ExitError)
		if !exited || exitErr.ExitCode() != 1 || sent == 0 || recv == sent {
			result.Status = activechecks.StatusDown
			result.Error = err
			result.Message = fmt.Sprintf("fping failed: %v", err)
			if output != "" {
				diagnostic := output
				if len(diagnostic) > 512 {
					diagnostic = diagnostic[:512]
				}
				result.Message += ": " + diagnostic
			}
			return result, nil
		}
	}
	if sent == 0 {
		result.Status = activechecks.StatusDown
		result.Message = "fping returned no valid packet summary"
		result.Error = fmt.Errorf("missing fping packet summary")
		return result, nil
	}
	if sent != cfg.Count {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("fping returned incomplete packet summary: %d of %d samples", sent, cfg.Count)
		result.Error = fmt.Errorf("incomplete fping packet summary")
		return result, nil
	}

	// Determine status based on packet loss
	switch {
	case packetLoss >= 100:
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("100%% packet loss to %s", target)
	case packetLoss > 0:
		result.Status = activechecks.StatusDegraded
		result.Message = fmt.Sprintf("%.0f%% packet loss to %s (avg %dms)", packetLoss, target, avgLatency)
	default:
		result.Status = activechecks.StatusUp
		result.Message = fmt.Sprintf("Ping %s: %d packets, 0%% loss, avg %dms", target, sent, avgLatency)
	}

	return result, nil
}

func parsePingSummary(output string) (sent, recv int, totalRtt float64) {
	for _, line := range strings.Split(output, "\n") {
		// The separator is the final colon, after any IPv6 address colons.
		separator := strings.LastIndex(line, ":")
		if separator < 0 || strings.TrimSpace(line[:separator]) == "" {
			continue
		}
		fields := strings.Fields(line[separator+1:])
		if len(fields) == 0 {
			continue
		}
		valid, received, total := true, 0, 0.0
		for _, field := range fields {
			if field == "-" {
				continue
			}
			rtt, err := strconv.ParseFloat(field, 64)
			if err != nil || rtt < 0 || math.IsNaN(rtt) || math.IsInf(rtt, 0) {
				valid = false
				break
			}
			received++
			total += rtt
		}
		if valid {
			sent, recv, totalRtt = len(fields), received, total
		}
	}
	return sent, recv, totalRtt
}
