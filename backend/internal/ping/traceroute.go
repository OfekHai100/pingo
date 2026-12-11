package ping

import (
	"context"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var traceIPv4Pattern = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

type traceRun struct {
	hops          []string
	reachedTarget bool
}

// TraceRoute runs tracert/traceroute and returns parsed hop IP addresses.
func TraceRoute(ctx context.Context, targetIP string, maxHops int, timeoutPerHopMs int) ([]string, error) {
	result, err := runTrace(ctx, targetIP, maxHops, timeoutPerHopMs)
	if err != nil {
		return nil, err
	}
	return result.hops, nil
}

// TraceOneBefore runs tracert/traceroute and returns the last reachable hop
// before the route fails to reach the destination.
func TraceOneBefore(ctx context.Context, targetIP string, maxHops int, timeoutPerHopMs int) (string, error) {
	result, err := runTrace(ctx, targetIP, maxHops, timeoutPerHopMs)
	if err != nil {
		return "", err
	}

	if result.reachedTarget || len(result.hops) == 0 {
		return "", nil
	}
	return result.hops[len(result.hops)-1], nil
}

func runTrace(ctx context.Context, targetIP string, maxHops int, timeoutPerHopMs int) (*traceRun, error) {
	if maxHops <= 0 {
		maxHops = 8
	}
	if timeoutPerHopMs <= 0 {
		timeoutPerHopMs = 350
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cmdName, args, timeout := traceCommand(targetIP, maxHops, timeoutPerHopMs)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, cmdName, args...).CombinedOutput()
	if len(out) == 0 && err != nil {
		return nil, err
	}

	result := parseTrace(string(out), targetIP)
	return result, nil
}

func traceCommand(targetIP string, maxHops int, timeoutPerHopMs int) (string, []string, time.Duration) {
	if runtime.GOOS == "windows" {
		args := []string{
			"-d",
			"-h", strconv.Itoa(maxHops),
			"-w", strconv.Itoa(timeoutPerHopMs),
			targetIP,
		}
		timeout := time.Duration(maxHops*timeoutPerHopMs*3+2000) * time.Millisecond
		return "tracert", args, timeout
	}

	probeTimeoutSec := (timeoutPerHopMs + 999) / 1000
	if probeTimeoutSec <= 0 {
		probeTimeoutSec = 1
	}
	args := []string{
		"-n",
		"-m", strconv.Itoa(maxHops),
		"-q", "1",
		"-w", strconv.Itoa(probeTimeoutSec),
		targetIP,
	}
	timeout := time.Duration(maxHops*probeTimeoutSec*1000+2000) * time.Millisecond
	return "traceroute", args, timeout
}

func parseTrace(output string, targetIP string) *traceRun {
	targetParsed := net.ParseIP(strings.TrimSpace(targetIP))
	hops := make([]string, 0, 16)
	reachedTarget := false

	lines := strings.Split(output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if _, err := strconv.Atoi(fields[0]); err != nil {
			continue
		}

		lowerLine := strings.ToLower(line)
		ips := traceIPv4Pattern.FindAllString(line, -1)
		if len(ips) > 0 {
			selected := ips[0]
			for _, ip := range ips {
				if targetParsed != nil {
					candidate := net.ParseIP(strings.TrimSpace(ip))
					if candidate != nil && candidate.Equal(targetParsed) {
						selected = ip
						reachedTarget = true
						break
					}
				} else if strings.TrimSpace(ip) == strings.TrimSpace(targetIP) {
					selected = ip
					reachedTarget = true
					break
				}
			}
			hops = append(hops, selected)
			if reachedTarget {
				break
			}
			continue
		}

		if strings.Contains(line, "*") || strings.Contains(lowerLine, "timed out") || strings.Contains(lowerLine, "unreachable") {
			break
		}
	}

	return &traceRun{
		hops:          hops,
		reachedTarget: reachedTarget,
	}
}
