// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package alerts

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// AlertsFileName persists remote alert channel settings inside dataDir.
	AlertsFileName = "alerts-syncds.json"
	// SecretMask replaces secret tokens/passwords in API GET responses and preserves stored secrets on POST.
	SecretMask = "***"
	keepSecret = "__KEEP__"
)

// TelegramConfig defines Telegram Bot API delivery settings.
type TelegramConfig struct {
	Enabled  bool   `json:"enabled"`
	BotToken string `json:"botToken,omitempty"`
	ChatID   string `json:"chatId,omitempty"`
}

// WebhookConfig defines HTTP POST webhook delivery with optional HMAC-SHA256 signing.
type WebhookConfig struct {
	Enabled    bool   `json:"enabled"`
	URL        string `json:"url,omitempty"`
	HMACSecret string `json:"hmacSecret,omitempty"`
}

// EmailConfig defines SMTP email notification settings.
type EmailConfig struct {
	Enabled  bool   `json:"enabled"`
	SMTPHost string `json:"smtpHost,omitempty"`
	SMTPPort int    `json:"smtpPort,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
}

// AlertsConfig stores multi-channel alert settings and deduplication cooldown.
type AlertsConfig struct {
	Enabled         bool           `json:"enabled"`
	CooldownMinutes int            `json:"cooldownMinutes"`
	Events          []string       `json:"events,omitempty"`
	Telegram        TelegramConfig `json:"telegram"`
	Webhook         WebhookConfig  `json:"webhook"`
	Email           EmailConfig    `json:"email"`
}

// AlertEvent describes an operational event dispatched to enabled alert channels.
type AlertEvent struct {
	Type      string    `json:"type"`
	Severity  string    `json:"severity"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	DeviceID  string    `json:"deviceId,omitempty"`
	FolderID  string    `json:"folderId,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// DispatchReport summarizes delivery outcomes across configured alert channels.
type DispatchReport struct {
	SentChannels    []string          `json:"sentChannels,omitempty"`
	Errors          map[string]string `json:"errors,omitempty"`
	SkippedCooldown bool              `json:"skippedCooldown,omitempty"`
}

// AnySent reports whether at least one alert channel accepted the event.
func (r DispatchReport) AnySent() bool {
	return len(r.SentChannels) > 0
}

// Dispatcher persists channel config, enforces cooldowns, and sends remote alerts.
type Dispatcher struct {
	mu              sync.Mutex
	configPath      string
	cfg             AlertsConfig
	lastSent        map[string]time.Time
	httpClient      *http.Client
	telegramAPIBase string
	sendMailFn      func(addr, username, password, from string, to []string, msg []byte) error
	nowFn           func() time.Time
}

// NewDispatcher loads or initializes an alert dispatcher storing config inside dataDir.
func NewDispatcher(dataDir string) (*Dispatcher, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("alerts config directory is required")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create alerts directory: %w", err)
	}
	cfgPath := filepath.Join(dataDir, AlertsFileName)
	d := &Dispatcher{
		configPath: cfgPath,
		cfg: AlertsConfig{
			CooldownMinutes: 15,
			Email:           EmailConfig{SMTPPort: 587},
		},
		lastSent:        make(map[string]time.Time),
		httpClient:      &http.Client{Timeout: 10 * time.Second},
		telegramAPIBase: "https://api.telegram.org",
		nowFn:           time.Now,
	}
	d.sendMailFn = d.defaultSendMail

	if bs, err := os.ReadFile(cfgPath); err == nil && len(bytes.TrimSpace(bs)) > 0 {
		var loaded AlertsConfig
		if uErr := json.Unmarshal(bs, &loaded); uErr == nil {
			if loaded.CooldownMinutes <= 0 {
				loaded.CooldownMinutes = 15
			}
			if loaded.Email.SMTPPort <= 0 {
				loaded.Email.SMTPPort = 587
			}
			d.cfg = loaded
		}
	}
	return d, nil
}

func mergeSecret(existing, incoming string) string {
	trimmed := strings.TrimSpace(incoming)
	if trimmed == SecretMask || trimmed == keepSecret {
		return existing
	}
	return trimmed
}

// UpdateConfig validates, merges masked secrets, and persists cfg atomically to disk.
func (d *Dispatcher) UpdateConfig(incoming AlertsConfig) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if incoming.CooldownMinutes <= 0 {
		incoming.CooldownMinutes = 15
	}
	if incoming.Email.SMTPPort <= 0 {
		incoming.Email.SMTPPort = 587
	}
	incoming.Telegram.BotToken = mergeSecret(d.cfg.Telegram.BotToken, incoming.Telegram.BotToken)
	incoming.Webhook.HMACSecret = mergeSecret(d.cfg.Webhook.HMACSecret, incoming.Webhook.HMACSecret)
	incoming.Email.Password = mergeSecret(d.cfg.Email.Password, incoming.Email.Password)

	if incoming.Webhook.Enabled && strings.TrimSpace(incoming.Webhook.URL) == "" {
		return errors.New("webhook URL is required when webhook alerts are enabled")
	}
	if incoming.Telegram.Enabled && (incoming.Telegram.BotToken == "" || strings.TrimSpace(incoming.Telegram.ChatID) == "") {
		return errors.New("Telegram bot token and chat ID are required when Telegram alerts are enabled")
	}
	if incoming.Email.Enabled && (strings.TrimSpace(incoming.Email.SMTPHost) == "" || strings.TrimSpace(incoming.Email.From) == "" || strings.TrimSpace(incoming.Email.To) == "") {
		return errors.New("SMTP host, From, and To addresses are required when email alerts are enabled")
	}

	raw, err := json.MarshalIndent(incoming, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal alerts config: %w", err)
	}
	tmpPath := d.configPath + ".tmp"
	if err := os.WriteFile(tmpPath, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("write alerts config: %w", err)
	}
	if err := os.Rename(tmpPath, d.configPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("save alerts config: %w", err)
	}
	d.cfg = incoming
	return nil
}

// RedactedConfig returns a safe copy with all tokens and passwords replaced by SecretMask.
func (d *Dispatcher) RedactedConfig() AlertsConfig {
	d.mu.Lock()
	defer d.mu.Unlock()

	out := d.cfg
	out.Events = append([]string(nil), d.cfg.Events...)
	if out.Telegram.BotToken != "" {
		out.Telegram.BotToken = SecretMask
	}
	if out.Webhook.HMACSecret != "" {
		out.Webhook.HMACSecret = SecretMask
	}
	if out.Email.Password != "" {
		out.Email.Password = SecretMask
	}
	return out
}

func (d *Dispatcher) rawConfig() AlertsConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg
}

// Notify delivers evt across enabled channels while honoring CooldownMinutes unless force is true.
func (d *Dispatcher) Notify(ctx context.Context, evt AlertEvent, force bool) DispatchReport {
	d.mu.Lock()
	cfg := d.cfg
	now := d.nowFn().UTC()
	if evt.Timestamp.IsZero() {
		evt.Timestamp = now
	}
	if !force && !cfg.Enabled {
		d.mu.Unlock()
		return DispatchReport{}
	}
	if !force && len(cfg.Events) > 0 && !containsEvent(cfg.Events, evt.Type) {
		d.mu.Unlock()
		return DispatchReport{}
	}
	dedupKey := strings.Join([]string{evt.Type, evt.FolderID, evt.DeviceID}, "|")
	cooldown := time.Duration(cfg.CooldownMinutes) * time.Minute
	if !force && cooldown > 0 {
		if prev, ok := d.lastSent[dedupKey]; ok && now.Sub(prev) < cooldown {
			d.mu.Unlock()
			return DispatchReport{SkippedCooldown: true}
		}
	}
	d.mu.Unlock()

	rep := DispatchReport{Errors: make(map[string]string)}
	if cfg.Telegram.Enabled {
		if err := d.sendTelegram(ctx, cfg.Telegram, evt); err != nil {
			rep.Errors["telegram"] = err.Error()
		} else {
			rep.SentChannels = append(rep.SentChannels, "telegram")
		}
	}
	if cfg.Webhook.Enabled {
		if err := d.sendWebhook(ctx, cfg.Webhook, evt); err != nil {
			rep.Errors["webhook"] = err.Error()
		} else {
			rep.SentChannels = append(rep.SentChannels, "webhook")
		}
	}
	if cfg.Email.Enabled {
		if err := d.sendEmail(cfg.Email, evt); err != nil {
			rep.Errors["email"] = err.Error()
		} else {
			rep.SentChannels = append(rep.SentChannels, "email")
		}
	}
	if len(rep.Errors) == 0 {
		rep.Errors = nil
	}
	if !force && rep.AnySent() {
		d.mu.Lock()
		d.lastSent[dedupKey] = now
		d.mu.Unlock()
	}
	return rep
}

func containsEvent(list []string, target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	for _, v := range list {
		if strings.ToLower(strings.TrimSpace(v)) == t {
			return true
		}
	}
	return false
}

func (d *Dispatcher) sendTelegram(ctx context.Context, cfg TelegramConfig, evt AlertEvent) error {
	text := fmt.Sprintf("[%s] %s\n%s", strings.ToUpper(evt.Severity), evt.Title, evt.Message)
	bodyBytes, _ := json.Marshal(map[string]any{
		"chat_id": cfg.ChatID,
		"text":    text,
	})
	endpoint := strings.TrimRight(d.telegramAPIBase, "/") + "/bot" + cfg.BotToken + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("telegram HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (d *Dispatcher) sendWebhook(ctx context.Context, cfg WebhookConfig, evt AlertEvent) error {
	bodyBytes, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-SyncDS-Event", evt.Type)
	if cfg.HMACSecret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.HMACSecret))
		_, _ = mac.Write(bodyBytes)
		req.Header.Set("X-SyncDS-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("webhook HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (d *Dispatcher) sendEmail(cfg EmailConfig, evt AlertEvent) error {
	port := cfg.SMTPPort
	if port <= 0 {
		port = 587
	}
	addr := net.JoinHostPort(strings.TrimSpace(cfg.SMTPHost), strconv.Itoa(port))
	recipients := strings.Split(cfg.To, ",")
	cleanTo := make([]string, 0, len(recipients))
	for _, r := range recipients {
		if trimmed := strings.TrimSpace(r); trimmed != "" {
			cleanTo = append(cleanTo, trimmed)
		}
	}
	if len(cleanTo) == 0 {
		return errors.New("no valid email recipients")
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: [Sync DS %s] %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\nTime: %s\r\n",
		cfg.From, strings.Join(cleanTo, ", "), strings.ToUpper(evt.Severity), evt.Title, evt.Message, evt.Timestamp.Format(time.RFC3339))
	return d.sendMailFn(addr, cfg.Username, cfg.Password, cfg.From, cleanTo, []byte(msg))
}

func (d *Dispatcher) defaultSendMail(addr, username, password, from string, to []string, msg []byte) error {
	host, _, _ := net.SplitHostPort(addr)
	var auth smtp.Auth
	if username != "" || password != "" {
		auth = smtp.PlainAuth("", username, password, host)
	}
	return smtp.SendMail(addr, auth, from, to, msg)
}
