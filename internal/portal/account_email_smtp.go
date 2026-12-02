package portal

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

const accountEmailSMTPTimeout = 8 * time.Second
const djangoSMTPBackend = "django.core.mail.backends.smtp.EmailBackend"

// AccountEmailSMTPSettings represents the GlitchTip environment's SMTP configuration.
type AccountEmailSMTPSettings struct {
	URL, Backend, Sender, Enabled  string
	Host, Port, Username, Password string
	UseTLS, UseSSL, Timeout        string
}

// AccountEmailSMTP holds the configured relay and sender for account email.
type AccountEmailSMTP struct {
	scheme   string
	host     string
	endpoint string
	login    *url.Userinfo
	sender   mail.Address
	envelope string
	timeout  time.Duration
}

// ParseAccountEmailSMTP reads the GlitchTip SMTP URL or individual relay settings for shared storage.
func ParseAccountEmailSMTP(settings AccountEmailSMTPSettings) (*AccountEmailSMTP, error) {
	enabledValue := strings.TrimSpace(settings.Enabled)
	enabled, valid := smtpBool(enabledValue)
	if !valid {
		return nil, errors.New("EMAIL_ENABLED must be a boolean")
	}
	if enabledValue != "" && !enabled {
		return nil, nil
	}
	explicitBackend := settings.Backend != "" && settings.Backend != djangoSMTPBackend
	if !enabled && !explicitBackend && settings.URL == "" && settings.Host == "" && settings.Port == "" &&
		settings.Username == "" && settings.Password == "" && settings.UseTLS == "" && settings.UseSSL == "" && settings.Timeout == "" {
		return nil, nil
	}
	relay, err := smtpRelay(settings, explicitBackend)
	if err != nil {
		return nil, err
	}
	port := relay.Port()
	if settings.URL == "" && settings.Port != "" {
		port = settings.Port
	}
	switch relay.Scheme {
	case "smtp", "smtp+tls":
		if port == "" {
			port = "25"
		}
	case "smtp+ssl":
		if port == "" {
			port = "465"
		}
	default:
		return nil, errors.New("EMAIL_URL must use smtp, smtp+tls or smtp+ssl")
	}
	if value, err := strconv.ParseUint(port, 10, 16); err != nil || value == 0 {
		return nil, errors.New("SMTP port must be between 1 and 65535")
	}
	if relay.User != nil && relay.User.Username() == "" {
		return nil, errors.New("SMTP username must not be empty when credentials are configured")
	}
	from := settings.Sender
	if from == "" {
		from = "webmaster@localhost"
	}
	sender, err := mail.ParseAddress(from)
	if err != nil || len(from) > 512 || strings.ContainsAny(from, "\r\n") {
		return nil, errors.New("DEFAULT_FROM_EMAIL must be a valid sender address")
	}
	envelope, err := smtpEnvelopeAddress(sender.Address)
	if err != nil {
		return nil, errors.New("DEFAULT_FROM_EMAIL must be a valid sender address")
	}
	timeout := accountEmailSMTPTimeout
	if settings.Timeout != "" {
		seconds, err := strconv.ParseUint(settings.Timeout, 10, 32)
		if err != nil || seconds == 0 {
			return nil, errors.New("EMAIL_TIMEOUT must be a positive number of seconds")
		}
		timeout = min(timeout, time.Duration(seconds)*time.Second)
	}
	host := relay.Hostname()
	return &AccountEmailSMTP{
		scheme: relay.Scheme, host: host, endpoint: net.JoinHostPort(host, port),
		login: relay.User, sender: *sender, envelope: envelope, timeout: timeout,
	}, nil
}

func smtpRelay(settings AccountEmailSMTPSettings, explicitBackend bool) (*url.URL, error) {
	if settings.URL != "" {
		relay, err := url.Parse(settings.URL)
		if err != nil || relay.Hostname() == "" || relay.Opaque != "" ||
			(relay.Path != "" && relay.Path != "/") || relay.RawQuery != "" || relay.ForceQuery || relay.Fragment != "" {
			return nil, errors.New("EMAIL_URL must be an SMTP relay URL")
		}
		return relay, nil
	}
	if explicitBackend {
		return nil, errors.New("EMAIL_BACKEND must select SMTP for account email delivery")
	}
	useTLS, validTLS := smtpBool(settings.UseTLS)
	useSSL, validSSL := smtpBool(settings.UseSSL)
	if !validTLS || !validSSL || (useTLS && useSSL) {
		return nil, errors.New("EMAIL_USE_TLS and EMAIL_USE_SSL must select at most one TLS mode")
	}
	scheme := "smtp"
	if useTLS {
		scheme = "smtp+tls"
	}
	if useSSL {
		scheme = "smtp+ssl"
	}
	host := strings.Trim(settings.Host, "[]")
	if host == "" {
		host = "localhost"
	}
	if strings.ContainsAny(host, "/@?# \t\r\n") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return nil, errors.New("EMAIL_HOST must be an SMTP relay hostname")
	}
	relay := &url.URL{Scheme: scheme, Host: host}
	if settings.Port != "" {
		relay.Host = net.JoinHostPort(host, settings.Port)
	} else if strings.Contains(host, ":") {
		relay.Host = "[" + host + "]"
	}
	if settings.Username != "" || settings.Password != "" {
		relay.User = url.UserPassword(settings.Username, settings.Password)
	}
	return relay, nil
}

func smtpBool(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "on", "yes", "y", "ok", "1":
		return true, true
	case "", "false", "off", "no", "n", "0":
		return false, true
	default:
		return false, false
	}
}

func (m *AccountEmailSMTP) sendConfirmation(ctx context.Context, email, link string) error {
	return m.sendMessage(ctx, email, "Confirm your GoodSentry email address",
		"Confirm your email address:\r\n\r\n"+link+"\r\n")
}

func (m *AccountEmailSMTP) sendMessage(ctx context.Context, email, subject, body string) error {
	recipient, err := smtpEnvelopeAddress(email)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", m.endpoint)
	if err != nil {
		return err
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := raw.SetDeadline(deadline); err != nil {
		return err
	}

	var connection net.Conn = raw
	tlsConfig := &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}
	if m.scheme == "smtp+ssl" {
		connection = tls.Client(raw, tlsConfig)
	}
	client, err := smtp.NewClient(connection, m.host)
	if err != nil {
		return err
	}
	defer client.Close()
	if m.scheme != "smtp+ssl" {
		startTLS, _ := client.Extension("STARTTLS")
		if startTLS {
			if err := client.StartTLS(tlsConfig); err != nil {
				return err
			}
		} else if m.scheme == "smtp+tls" || m.login != nil {
			return errors.New("SMTP relay did not offer TLS")
		}
	}
	if m.login != nil {
		password, _ := m.login.Password()
		if err := client.Auth(smtp.PlainAuth("", m.login.Username(), password, m.host)); err != nil {
			return err
		}
	}
	if canUTF8, _ := client.Extension("SMTPUTF8"); !canUTF8 && (len(recipient) != utf8.RuneCountInString(recipient) ||
		len(m.envelope) != utf8.RuneCountInString(m.envelope)) {
		return errors.New("SMTP relay does not support internationalized addresses")
	}
	if err := client.Mail(m.envelope); err != nil {
		return err
	}
	if err := client.Rcpt(recipient); err != nil {
		return err
	}
	message, err := client.Data()
	if err != nil {
		return err
	}
	to := (&mail.Address{Address: recipient}).String()
	if _, err := fmt.Fprintf(message, "From: %s\r\nTo: %s\r\nSubject: %s\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		m.sender.String(), to, subject, body); err != nil {
		return err
	}
	if err := message.Close(); err != nil {
		return err
	}
	_ = client.Quit()
	return nil
}

func smtpEnvelopeAddress(address string) (string, error) {
	at := strings.LastIndexByte(address, '@')
	if at <= 0 {
		return "", errors.New("invalid SMTP address")
	}
	domain, err := idna.Lookup.ToASCII(address[at+1:])
	if err != nil || domain == "" {
		return "", errors.New("invalid SMTP address domain")
	}
	return address[:at+1] + domain, nil
}
