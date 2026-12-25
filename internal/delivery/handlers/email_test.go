package handlers

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEmailLimit(t *testing.T) {
	var service EmailService
	for i := 0; i < 11; i++ {
		if service.allow("ip", time.Hour, 10) != (i < 10) {
			t.Fatalf("request %d", i+1)
		}
	}
	if !service.allow("address", time.Minute, 1) || service.allow("address", time.Minute, 1) {
		t.Fatal("address limit")
	}
}

func TestSendMail(t *testing.T) {
	for _, implicit := range []bool{false, true} {
		cert := httptest.NewTLSServer(nil)
		defer cert.Close()
		roots := x509.NewCertPool()
		roots.AddCert(cert.Certificate())
		server, client := net.Pipe()
		defer client.Close()
		client.SetDeadline(time.Now().Add(4 * time.Second))
		t.Setenv("SMTP_USER", "")
		received := make(chan string, 1)
		go func() {
			defer server.Close()
			upgrade := func() { server = tls.Server(server, cert.TLS) }
			if implicit {
				upgrade()
			}
			fmt.Fprint(server, "220 localhost ready\r\n")
			reader := bufio.NewReader(server)
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				switch {
				case strings.HasPrefix(line, "EHLO"):
					fmt.Fprint(server, "250-localhost\r\n250 STARTTLS\r\n")
				case strings.HasPrefix(line, "STARTTLS"):
					fmt.Fprint(server, "220 ready\r\n")
					upgrade()
					reader = bufio.NewReader(server)
				case strings.HasPrefix(line, "DATA"):
					fmt.Fprint(server, "354 data\r\n")
					var body strings.Builder
					for {
						line, err = reader.ReadString('\n')
						if err != nil {
							return
						}
						if line == ".\r\n" {
							break
						}
						body.WriteString(line)
					}
					received <- body.String()
					fmt.Fprint(server, "250 ok\r\n")
					return
				default:
					fmt.Fprint(server, "250 ok\r\n")
				}
			}
		}()
		link := "https://example.test/verify-email#123"
		if err := sendMail(client, &tls.Config{ServerName: "example.com", RootCAs: roots}, implicit, "sender@example.test", "recipient@example.test", "Verify", link); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(<-received, link) {
			t.Fatal("missing verification link")
		}
	}
}
