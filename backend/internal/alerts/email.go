package alerts

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net/smtp"
	"strings"
	"time"
)

// EmailNotifier sends critical status changes over SMTP, e.g. to an
// internal Exchange/Outlook relay. Auth is only attempted when Username is
// set, so relays that permit anonymous submission from trusted internal
// hosts work without credentials.
type EmailNotifier struct {
	cfg      EmailSettings
	sendMail func(cfg EmailSettings, from string, to []string, msg []byte) error
}

func NewEmailNotifier(cfg EmailSettings) *EmailNotifier {
	return &EmailNotifier{cfg: cfg, sendMail: sendSMTP}
}

func newEmailNotifierWithSender(cfg EmailSettings, sendMail func(EmailSettings, string, []string, []byte) error) *EmailNotifier {
	return &EmailNotifier{cfg: cfg, sendMail: sendMail}
}

func (n *EmailNotifier) Enabled() bool {
	return n != nil && n.cfg.SMTPHost != "" && n.cfg.From != "" && len(n.cfg.To) > 0
}

func (n *EmailNotifier) NotifyCriticalStatusChange(ctx context.Context, event StatusChangeEvent) error {
	if !n.Enabled() {
		return nil
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}

	subject := fmt.Sprintf("[Pingo] %s is %s", event.Device.Name, event.NewStatus)
	body := fmt.Sprintf(
		"%s changed from %s to %s at %s.\r\n\r\nIP: %s\r\nDashboard: %s\r\nPanel: %s\r\n",
		event.Device.Name, event.PrevStatus, event.NewStatus, event.Timestamp.Format("02/01/2006 15:04"),
		event.IP, event.Device.DashboardName, event.Device.PanelName,
	)
	msg := buildMIMEMessage(n.cfg.From, n.cfg.To, subject, body)

	if err := n.sendMail(n.cfg, n.cfg.From, n.cfg.To, msg); err != nil {
		return fmt.Errorf("send alert email: %w", err)
	}
	return nil
}

func (n *EmailNotifier) NotifyCriticalStatusChangeAsync(ctx context.Context, event StatusChangeEvent) {
	if !n.Enabled() {
		return
	}
	go func() {
		if err := n.NotifyCriticalStatusChange(context.Background(), event); err != nil {
			log.Printf("alerts: failed to send critical device status change email for device %d: %v", event.Device.ID, err)
		}
	}()
}

func buildMIMEMessage(from string, to []string, subject, body string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(to, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", subject)
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n\r\n")
	b.WriteString(body)
	return []byte(b.String())
}

func sendSMTP(cfg EmailSettings, from string, to []string, msg []byte) error {
	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)
	var auth smtp.Auth
	if cfg.Username != "" {
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.SMTPHost)
	}
	if cfg.UseImplicitTLS {
		return sendSMTPImplicitTLS(cfg, addr, auth, from, to, msg)
	}
	return smtp.SendMail(addr, auth, from, to, msg)
}

// sendSMTPImplicitTLS handles relays that expect TLS from the first byte
// (typically port 465) rather than plaintext-then-STARTTLS, which is what
// net/smtp.SendMail assumes.
func sendSMTPImplicitTLS(cfg EmailSettings, addr string, auth smtp.Auth, from string, to []string, msg []byte) error {
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: cfg.SMTPHost})
	if err != nil {
		return fmt.Errorf("tls dial: %w", err)
	}
	defer conn.Close()

	c, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Close()

	if auth != nil {
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(auth); err != nil {
				return fmt.Errorf("smtp auth: %w", err)
			}
		}
	}
	if err := c.Mail(from); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp rcpt %s: %w", rcpt, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close: %w", err)
	}
	return c.Quit()
}
