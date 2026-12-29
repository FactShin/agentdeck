package tailnet

import (
	"crypto/tls"
	"errors"
)

const protocol = "agentdeck/1"

// tlsConfig works for both sides. The usual checks of names, dates and
// authorities are off because there is nothing to look up: check decides, and
// it has to compare the fingerprint of the whole certificate. TLS itself still
// proves that the other side holds the certificate's key.
func tlsConfig(id Identity, check func(fingerprint string) error) *tls.Config {
	return &tls.Config{
		Certificates:           []tls.Certificate{{Certificate: [][]byte{id.cert}, PrivateKey: id.key}},
		MinVersion:             tls.VersionTLS13,
		MaxVersion:             tls.VersionTLS13,
		NextProtos:             []string{protocol},
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true,
		InsecureSkipVerify:     true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if s.Version != tls.VersionTLS13 || s.NegotiatedProtocol != protocol {
				return errors.New("the other side does not speak agentdeck")
			}
			if len(s.PeerCertificates) != 1 {
				return errors.New("the other side did not send exactly one certificate")
			}
			return check(peerFingerprint(s))
		},
	}
}

func peerFingerprint(s tls.ConnectionState) string {
	return Fingerprint(s.PeerCertificates[0].Raw)
}
