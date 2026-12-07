// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	// ALPNPair negotiates Sync DS 6-Digit PIN & bundle pairing over existing listeners.
	ALPNPair = "syncds-pair/1"
	// ALPNBenchmark negotiates zero-disk P2P latency & throughput benchmarks over existing listeners.
	ALPNBenchmark = "syncds-bench/1"

	benchMaxHeaderBytes = 4096
	benchMaxDuration    = 15 * time.Second
	benchDefaultDur     = 2 * time.Second
	benchMaxBytes       = 256 << 20
	benchChunkSize      = 64 << 10

	benchOpPing       byte = 0x01
	benchOpPong       byte = 0x81
	benchOpUpChunk    byte = 0x02
	benchOpUpEnd      byte = 0x03
	benchOpUpAck      byte = 0x83
	benchOpDownStart  byte = 0x04
	benchOpDownChunk  byte = 0x05
	benchOpDownEnd    byte = 0x85
)

// Benchmarker is an optional interface implemented by connections.Service to run
// memory-to-memory speed & latency probes against paired connected devices.
type Benchmarker interface {
	BenchmarkDevice(ctx context.Context, deviceID protocol.DeviceID, duration time.Duration) (BenchmarkResult, error)
}

// BenchmarkResult captures observed RTT, jitter, and bidirectional Mbps for a peer link.
type BenchmarkResult struct {
	DeviceID      string    `json:"deviceID"`
	Transport     string    `json:"transport"`
	PingCount     int       `json:"pingCount"`
	MinRTTMs      float64   `json:"minRttMs"`
	AvgRTTMs      float64   `json:"avgRttMs"`
	P95RTTMs      float64   `json:"p95RttMs"`
	JitterMs      float64   `json:"jitterMs"`
	UploadMbps    float64   `json:"uploadMbps"`
	DownloadMbps  float64   `json:"downloadMbps"`
	BytesMeasured int64     `json:"bytesMeasured"`
	DurationMs    int64     `json:"durationMs"`
	MeasuredAt    time.Time `json:"measuredAt"`
}

type benchRequest struct {
	Pings      int   `json:"pings"`
	DurationMs int64 `json:"durationMs"`
	MaxBytes   int64 `json:"maxBytes"`
}

// listenerTLSConfig clones base without mutating it, advertising Sync DS ALPN
// extensions alongside the primary BEP protocol.
func listenerTLSConfig(base *tls.Config, bepProto string) *tls.Config {
	if base == nil {
		return nil
	}
	cloned := base.Clone()
	primary := strings.TrimSpace(bepProto)
	if primary == "" && len(cloned.NextProtos) > 0 {
		primary = cloned.NextProtos[0]
	}
	if primary == "" {
		primary = "bep/1.0"
	}
	protos := make([]string, 0, len(cloned.NextProtos)+3)
	seen := map[string]bool{}
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			protos = append(protos, p)
		}
	}
	add(primary)
	add(ALPNPair)
	add(ALPNBenchmark)
	add(ALPNNote)
	for _, existing := range cloned.NextProtos {
		add(existing)
	}
	cloned.NextProtos = protos
	return cloned
}

type benchStream interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
}

func cloneTLSWithSingleALPN(base *tls.Config, alpn string) *tls.Config {
	c := base.Clone()
	c.NextProtos = []string{alpn}
	return c
}

func (s *service) BenchmarkDevice(ctx context.Context, deviceID protocol.DeviceID, duration time.Duration) (BenchmarkResult, error) {
	if deviceID == protocol.EmptyDeviceID || deviceID == s.myID {
		return BenchmarkResult{}, errors.New("invalid target device ID")
	}
	devCfg, ok := s.cfg.Device(deviceID)
	if !ok {
		return BenchmarkResult{}, errors.New("target device is not configured")
	}
	if devCfg.Paused {
		return BenchmarkResult{}, errors.New("target device is paused")
	}

	if duration <= 0 {
		duration = benchDefaultDur
	} else if duration > benchMaxDuration {
		duration = benchMaxDuration
	}

	addrs := s.resolveDeviceAddrs(ctx, devCfg)
	if len(addrs) == 0 {
		return BenchmarkResult{}, errors.New("no reachable addresses discovered for device")
	}

	tlsBench := cloneTLSWithSingleALPN(s.tlsCfg, ALPNBenchmark)
	var lastErr error

	for _, rawAddr := range addrs {
		uri, err := url.Parse(rawAddr)
		if err != nil {
			continue
		}
		scheme := strings.ToLower(uri.Scheme)
		switch {
		case strings.HasPrefix(scheme, "quic"):
			targetURI := fixupPort(uri, config.DefaultQUICPort)
			transportName := scheme
			res, err := runBenchmarkOverDial(ctx, func(dctx context.Context) (net.Conn, tls.ConnectionState, error) {
				udpAddr, rErr := net.ResolveUDPAddr(quicNetwork(targetURI), targetURI.Host)
				if rErr != nil {
					return nil, tls.ConnectionState{}, rErr
				}
				pc, lErr := net.ListenPacket("udp", ":0")
				if lErr != nil {
					return nil, tls.ConnectionState{}, lErr
				}
				tr := &quic.Transport{Conn: pc}
				sess, dErr := tr.Dial(dctx, udpAddr, tlsBench, quicConfig)
				if dErr != nil {
					_ = tr.Close()
					_ = pc.Close()
					return nil, tls.ConnectionState{}, dErr
				}
				stream, sErr := sess.OpenStreamSync(dctx)
				if sErr != nil {
					_ = sess.CloseWithError(1, sErr.Error())
					_ = tr.Close()
					_ = pc.Close()
					return nil, tls.ConnectionState{}, sErr
				}
				qConn := &quicTlsConn{Conn: sess, Stream: stream, createdConn: pc}
				return qConn, sess.ConnectionState().TLS, nil
			}, deviceID, transportName, duration)
			if err == nil {
				return res, nil
			}
			lastErr = err

		case strings.HasPrefix(scheme, "tcp"):
			targetURI := fixupPort(uri, config.DefaultTCPPort)
			netw := "tcp"
			if scheme == "tcp4" || scheme == "tcp6" {
				netw = scheme
			}
			res, err := runBenchmarkOverDial(ctx, func(dctx context.Context) (net.Conn, tls.ConnectionState, error) {
				dialer := &net.Dialer{Timeout: 5 * time.Second}
				raw, dErr := dialer.DialContext(dctx, netw, targetURI.Host)
				if dErr != nil {
					return nil, tls.ConnectionState{}, dErr
				}
				tc := tls.Client(raw, tlsBench)
				if hErr := tc.HandshakeContext(dctx); hErr != nil {
					_ = tc.Close()
					return nil, tls.ConnectionState{}, hErr
				}
				return tc, tc.ConnectionState(), nil
			}, deviceID, scheme, duration)
			if err == nil {
				return res, nil
			}
			lastErr = err
		}
	}

	if lastErr == nil {
		lastErr = errors.New("no direct QUIC or TCP benchmark endpoint available")
	}
	return BenchmarkResult{}, lastErr
}

type tlsDialFn func(context.Context) (net.Conn, tls.ConnectionState, error)

func runBenchmarkOverDial(ctx context.Context, dialFn tlsDialFn, expectedID protocol.DeviceID, transport string, duration time.Duration) (BenchmarkResult, error) {
	if duration <= 0 {
		duration = benchDefaultDur
	} else if duration > benchMaxDuration {
		duration = benchMaxDuration
	}

	dialCtx, cancel := context.WithTimeout(ctx, duration+10*time.Second)
	defer cancel()

	conn, cs, err := dialFn(dialCtx)
	if err != nil {
		return BenchmarkResult{}, err
	}
	defer conn.Close()

	if len(cs.PeerCertificates) != 1 {
		return BenchmarkResult{}, errors.New("peer presented invalid certificate chain")
	}
	peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
	if expectedID != protocol.EmptyDeviceID && peerID != expectedID {
		return BenchmarkResult{}, fmt.Errorf("device ID mismatch: got %s, want %s", peerID.Short(), expectedID.Short())
	}

	_ = conn.SetDeadline(time.Now().Add(duration + 8*time.Second))

	pings := 8
	req := benchRequest{
		Pings:      pings,
		DurationMs: duration.Milliseconds(),
		MaxBytes:   benchMaxBytes,
	}
	hdrBytes, _ := json.Marshal(req)
	hdrBytes = append(hdrBytes, '\n')
	if _, err := conn.Write(hdrBytes); err != nil {
		return BenchmarkResult{}, fmt.Errorf("write benchmark header: %w", err)
	}

	// Phase A: Echo RTT
	rtts := make([]float64, 0, pings)
	var pingBuf [16]byte
	var pongBuf [16]byte
	for i := 0; i < pings; i++ {
		pingBuf[0] = benchOpPing
		binary.BigEndian.PutUint32(pingBuf[1:5], uint32(i))
		binary.BigEndian.PutUint64(pingBuf[5:13], uint64(time.Now().UnixNano()))
		t0 := time.Now()
		if _, err := conn.Write(pingBuf[:]); err != nil {
			return BenchmarkResult{}, fmt.Errorf("write ping %d: %w", i, err)
		}
		if _, err := io.ReadFull(conn, pongBuf[:]); err != nil {
			return BenchmarkResult{}, fmt.Errorf("read pong %d: %w", i, err)
		}
		if pongBuf[0] != benchOpPong {
			return BenchmarkResult{}, fmt.Errorf("unexpected pong opcode 0x%x", pongBuf[0])
		}
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		if elapsedMs <= 0 {
			elapsedMs = 0.01
		}
		rtts = append(rtts, elapsedMs)
	}

	minRTT, avgRTT, p95RTT, jitter := summarizeRTTs(rtts)

	// Phase B: Upload burst (half duration, half maxBytes)
	halfDur := duration / 2
	if halfDur < 150*time.Millisecond {
		halfDur = 150 * time.Millisecond
	}
	halfMaxBytes := int64(benchMaxBytes / 2)

	chunk := make([]byte, benchChunkSize)
	var hdr5 [5]byte
	var upSent int64
	upStart := time.Now()
	upDeadline := upStart.Add(halfDur)
	for time.Now().Before(upDeadline) && upSent < halfMaxBytes {
		select {
		case <-ctx.Done():
			return BenchmarkResult{}, ctx.Err()
		default:
		}
		hdr5[0] = benchOpUpChunk
		binary.BigEndian.PutUint32(hdr5[1:5], uint32(len(chunk)))
		if _, err := conn.Write(hdr5[:]); err != nil {
			return BenchmarkResult{}, fmt.Errorf("write upload header: %w", err)
		}
		if _, err := conn.Write(chunk); err != nil {
			return BenchmarkResult{}, fmt.Errorf("write upload chunk: %w", err)
		}
		upSent += int64(len(chunk))
	}
	hdr5[0] = benchOpUpEnd
	binary.BigEndian.PutUint32(hdr5[1:5], 0)
	if _, err := conn.Write(hdr5[:]); err != nil {
		return BenchmarkResult{}, fmt.Errorf("write upload end: %w", err)
	}
	upElapsed := time.Since(upStart)

	var ack9 [9]byte
	if _, err := io.ReadFull(conn, ack9[:]); err != nil {
		return BenchmarkResult{}, fmt.Errorf("read upload ack: %w", err)
	}
	if ack9[0] != benchOpUpAck {
		return BenchmarkResult{}, fmt.Errorf("unexpected upload ack opcode 0x%x", ack9[0])
	}
	ackedUp := int64(binary.BigEndian.Uint64(ack9[1:9]))
	if ackedUp > 0 {
		upSent = ackedUp
	}

	// Phase C: Download burst
	hdr5[0] = benchOpDownStart
	binary.BigEndian.PutUint32(hdr5[1:5], 0)
	downStart := time.Now()
	if _, err := conn.Write(hdr5[:]); err != nil {
		return BenchmarkResult{}, fmt.Errorf("write download start: %w", err)
	}

	var downRecv int64
	for {
		if _, err := io.ReadFull(conn, hdr5[:]); err != nil {
			return BenchmarkResult{}, fmt.Errorf("read download frame: %w", err)
		}
		if hdr5[0] == benchOpDownEnd {
			break
		}
		if hdr5[0] != benchOpDownChunk {
			return BenchmarkResult{}, fmt.Errorf("unexpected download opcode 0x%x", hdr5[0])
		}
		n := int64(binary.BigEndian.Uint32(hdr5[1:5]))
		if n < 0 || n > benchChunkSize*4 {
			return BenchmarkResult{}, fmt.Errorf("invalid download chunk size %d", n)
		}
		if _, err := io.CopyN(io.Discard, conn, n); err != nil {
			return BenchmarkResult{}, fmt.Errorf("read download chunk: %w", err)
		}
		downRecv += n
	}
	downElapsed := time.Since(downStart)

	toMbps := func(bytes int64, d time.Duration) float64 {
		secs := d.Seconds()
		if secs <= 0.0001 {
			secs = 0.0001
		}
		return math.Round((float64(bytes)*8.0/secs/1e6)*100) / 100
	}

	totalDurMs := (upElapsed + downElapsed).Milliseconds()
	if totalDurMs < 1 {
		totalDurMs = 1
	}

	return BenchmarkResult{
		DeviceID:      peerID.String(),
		Transport:     transport,
		PingCount:     len(rtts),
		MinRTTMs:      round2(minRTT),
		AvgRTTMs:      round2(avgRTT),
		P95RTTMs:      round2(p95RTT),
		JitterMs:      round2(jitter),
		UploadMbps:    toMbps(upSent, upElapsed),
		DownloadMbps:  toMbps(downRecv, downElapsed),
		BytesMeasured: upSent + downRecv,
		DurationMs:    totalDurMs,
		MeasuredAt:    time.Now().UTC(),
	}, nil
}

func (s *service) handleBenchmarkConn(ctx context.Context, conn benchStream, cs tls.ConnectionState) {
	defer conn.Close()

	if len(cs.PeerCertificates) != 1 {
		return
	}
	peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
	if peerID == s.myID {
		return
	}
	if s.cfg == nil {
		return
	}
	devCfg, ok := s.cfg.Device(peerID)
	if !ok || devCfg.Paused {
		return
	}

	_ = conn.SetDeadline(time.Now().Add(benchMaxDuration + 10*time.Second))

	hdrLine, err := readLineLimited(conn, benchMaxHeaderBytes)
	if err != nil {
		return
	}
	var req benchRequest
	if err := json.Unmarshal(hdrLine, &req); err != nil {
		return
	}
	if req.Pings < 1 {
		req.Pings = 1
	} else if req.Pings > 30 {
		req.Pings = 30
	}
	dur := time.Duration(req.DurationMs) * time.Millisecond
	if dur < 250*time.Millisecond {
		dur = 250 * time.Millisecond
	} else if dur > benchMaxDuration {
		dur = benchMaxDuration
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 || maxBytes > benchMaxBytes {
		maxBytes = benchMaxBytes
	}

	// Phase A: Echo pings
	var frame [16]byte
	for i := 0; i < req.Pings; i++ {
		if _, err := io.ReadFull(conn, frame[:]); err != nil {
			return
		}
		if frame[0] != benchOpPing {
			return
		}
		frame[0] = benchOpPong
		if _, err := conn.Write(frame[:]); err != nil {
			return
		}
	}

	// Phase B: Receive upload burst
	var hdr5 [5]byte
	var upTotal int64
	for {
		if _, err := io.ReadFull(conn, hdr5[:]); err != nil {
			return
		}
		if hdr5[0] == benchOpUpEnd {
			break
		}
		if hdr5[0] != benchOpUpChunk {
			return
		}
		n := int64(binary.BigEndian.Uint32(hdr5[1:5]))
		if n < 0 || n > benchChunkSize*4 {
			return
		}
		if upTotal+n > maxBytes {
			return
		}
		if _, err := io.CopyN(io.Discard, conn, n); err != nil {
			return
		}
		upTotal += n
	}

	var ack9 [9]byte
	ack9[0] = benchOpUpAck
	binary.BigEndian.PutUint64(ack9[1:9], uint64(upTotal))
	if _, err := conn.Write(ack9[:]); err != nil {
		return
	}

	// Phase C: Send download burst
	if _, err := io.ReadFull(conn, hdr5[:]); err != nil {
		return
	}
	if hdr5[0] != benchOpDownStart {
		return
	}

	halfDur := dur / 2
	if halfDur < 150*time.Millisecond {
		halfDur = 150 * time.Millisecond
	}
	halfMax := maxBytes / 2
	chunk := make([]byte, benchChunkSize)
	downSent := int64(0)
	downDeadline := time.Now().Add(halfDur)

	for time.Now().Before(downDeadline) && downSent < halfMax {
		select {
		case <-ctx.Done():
			return
		default:
		}
		hdr5[0] = benchOpDownChunk
		binary.BigEndian.PutUint32(hdr5[1:5], uint32(len(chunk)))
		if _, err := conn.Write(hdr5[:]); err != nil {
			return
		}
		if _, err := conn.Write(chunk); err != nil {
			return
		}
		downSent += int64(len(chunk))
	}

	hdr5[0] = benchOpDownEnd
	binary.BigEndian.PutUint32(hdr5[1:5], 0)
	_, _ = conn.Write(hdr5[:])
}

func readLineLimited(r io.Reader, limit int) ([]byte, error) {
	buf := make([]byte, 0, 128)
	var b [1]byte
	for len(buf) < limit {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return nil, err
		}
		if b[0] == '\n' {
			return buf, nil
		}
		buf = append(buf, b[0])
	}
	return nil, errors.New("benchmark header exceeded size limit")
}

func summarizeRTTs(samples []float64) (minVal, avgVal, p95Val, jitterVal float64) {
	if len(samples) == 0 {
		return 0, 0, 0, 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)

	minVal = sorted[0]
	var sum float64
	for _, s := range samples {
		sum += s
	}
	avgVal = sum / float64(len(samples))

	p95Idx := int(math.Ceil(0.95*float64(len(sorted)))) - 1
	if p95Idx < 0 {
		p95Idx = 0
	} else if p95Idx >= len(sorted) {
		p95Idx = len(sorted) - 1
	}
	p95Val = sorted[p95Idx]

	if len(samples) > 1 {
		var diffSum float64
		for i := 1; i < len(samples); i++ {
			diffSum += math.Abs(samples[i] - samples[i-1])
		}
		jitterVal = diffSum / float64(len(samples)-1)
	}
	return minVal, avgVal, p95Val, jitterVal
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
