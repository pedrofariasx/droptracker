package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"os"
	"strings"
	"time"
)

type smtpConfig struct {
	host, port, mode, from, username, password string
}

func loadNotificationConfig() (*smtpConfig, time.Duration, error) {
	get := func(key string) string { return strings.TrimSpace(os.Getenv(key)) }
	if get("SMTP_HOST") == "" {
		return nil, 0, nil
	}
	m := &smtpConfig{host: get("SMTP_HOST"), port: get("SMTP_PORT"), mode: get("SMTP_TLS"), from: get("SMTP_FROM"), username: get("SMTP_USERNAME"), password: os.Getenv("SMTP_PASSWORD")}
	if m.mode == "" {
		m.mode = "starttls"
	}
	if m.port == "" {
		if m.mode == "implicit" {
			m.port = "465"
		} else {
			m.port = "587"
		}
	}
	if (m.mode != "starttls" && m.mode != "implicit") || !validEmail(m.from) || (m.username == "") != (m.password == "") || strings.ContainsAny(m.from, "\r\n") {
		return nil, 0, errors.New("SMTP: verifique SMTP_TLS, SMTP_FROM e o par SMTP_USERNAME/SMTP_PASSWORD")
	}
	port, err := net.LookupPort("tcp", m.port)
	if err != nil || port < 1 || strings.ContainsAny(m.host, " /\r\n") {
		return nil, 0, errors.New("SMTP_HOST ou SMTP_PORT inválido")
	}
	interval := 2 * time.Hour
	if raw := get("TRACKING_WATCH_INTERVAL"); raw != "" {
		interval, err = time.ParseDuration(raw)
		if err != nil || interval < time.Minute || interval > 24*time.Hour {
			return nil, 0, errors.New("TRACKING_WATCH_INTERVAL deve estar entre 1m e 24h")
		}
	}
	return m, interval, nil
}

func (m *smtpConfig) send(ctx context.Context, to, code, status, storeName, trackingURL string) error {
	if !validEmail(to) || strings.ContainsAny(to, "\r\n") || !trackingCode.MatchString(code) || strings.ContainsAny(storeName, "\r\n") || strings.ContainsAny(trackingURL, "\r\n") {
		return errors.New("invalid notification envelope")
	}
	storeName = strings.TrimSpace(storeName)
	trackingURL = strings.TrimSpace(trackingURL)
	subject := "Atualização da entrega " + code
	if storeName != "" {
		subject = storeName + ": atualização da entrega " + code
	}
	var body strings.Builder
	body.WriteString("Há uma atualização na sua entrega.\r\n\r\n")
	if storeName != "" {
		fmt.Fprintf(&body, "Loja: %s\r\n", storeName)
	}
	fmt.Fprintf(&body, "Código: %s\r\nSituação: %s\r\n", code, notificationStatus(status))
	if trackingURL != "" {
		fmt.Fprintf(&body, "\r\nAcompanhe sua entrega: %s\r\n", trackingURL)
	}
	body.WriteString("\r\nSe precisar de ajuda, entre em contato com a loja.\r\n")
	return m.deliver(ctx, to, subject, body.String())
}

func (m *smtpConfig) sendTest(ctx context.Context, to, storeName string) error {
	if !validEmail(to) || strings.ContainsAny(to, "\r\n") || strings.ContainsAny(storeName, "\r\n") {
		return errors.New("invalid test email envelope")
	}
	storeName = strings.TrimSpace(storeName)
	subject := "DropTracker: teste de envio SMTP"
	if storeName != "" {
		subject = storeName + " (DropTracker): teste de envio SMTP"
	}
	var body strings.Builder
	body.WriteString("Este é um e-mail de teste enviado pelo painel administrativo do DropTracker.\r\n\r\n")
	if storeName != "" {
		fmt.Fprintf(&body, "Loja configurada: %s\r\n", storeName)
	}
	body.WriteString("A configuração SMTP TLS aceitou esta mensagem com sucesso.\r\n")
	return m.deliver(ctx, to, subject, body.String())
}

func (m *smtpConfig) deliver(ctx context.Context, to, subject, body string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(m.host, m.port))
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	tlsConfig := &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}
	var transport net.Conn = conn
	if m.mode == "implicit" {
		secured := tls.Client(conn, tlsConfig)
		if err = secured.HandshakeContext(ctx); err != nil {
			return err
		}
		transport = secured
	}
	c, err := smtp.NewClient(transport, m.host)
	if err != nil {
		return err
	}
	defer c.Close()
	if m.mode == "starttls" {
		if err = c.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if m.username != "" {
		if err = c.Auth(smtp.PlainAuth("", m.username, m.password, m.host)); err != nil {
			return err
		}
	}
	if err = c.Mail(m.from); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", m.from, to, mime.QEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z)); err != nil {
		return err
	}
	q := quotedprintable.NewWriter(w)
	if _, err = fmt.Fprint(q, body); err != nil {
		return err
	}
	if err = q.Close(); err != nil {
		return err
	}
	// DATA acceptance is the result; a failed QUIT must not retry an accepted message.
	return w.Close()
}

func notificationStatus(status string) string {
	switch status {
	case "coletado":
		return "Pedido coletado"
	case "em_transito":
		return "Pedido em trânsito"
	case "saiu_para_entrega":
		return "Pedido saiu para entrega"
	case "entregue":
		return "Pedido entregue"
	case "falha_na_entrega":
		return "Não foi possível concluir a entrega"
	case "ocorrencia":
		return "Há uma ocorrência no transporte"
	default:
		return "Situação não informada"
	}
}
