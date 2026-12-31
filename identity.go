package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Identity is how the phone knows this computer. iPhones only allow an offline
// app over https, so the computer makes its own certificate. The key that signed
// it is thrown away at once, and the certificate only covers this computer's
// name and home network addresses, so it can never vouch for any other site.
type Identity struct {
	Host     string `json:"host"`
	PhoneKey string `json:"phoneKey"`
	Root     []byte `json:"root"`
	Leaf     []byte `json:"leaf"`
	LeafKey  []byte `json:"leafKey"`
	Until    string `json:"until"`
	cert     tls.Certificate
}

var hostOK = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func localHost() string {
	h, _ := os.Hostname()
	h = strings.ToLower(strings.SplitN(h, ".", 2)[0])
	if !hostOK.MatchString(h) {
		h = "kassett-pc"
	}
	return h + ".local"
}

func loadIdentity(data string) (*Identity, error) {
	p := filepath.Join(data, "phone.json")
	id := &Identity{}
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, id) == nil && id.use() == nil {
		return id, nil
	}
	id, err := newIdentity(localHost(), lanIPs())
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(id)
	if err != nil {
		return nil, err
	}
	return id, os.WriteFile(p, b, 0o600)
}

// use prepares the certificate and fails when it is broken or about to expire.
func (id *Identity) use() error {
	k, err := x509.ParseECPrivateKey(id.LeafKey)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(id.Leaf)
	if err != nil {
		return err
	}
	if time.Now().Add(7 * 24 * time.Hour).After(leaf.NotAfter) {
		return os.ErrDeadlineExceeded
	}
	id.cert = tls.Certificate{Certificate: [][]byte{id.Leaf, id.Root}, PrivateKey: k, Leaf: leaf}
	return nil
}

func newIdentity(host string, ips []net.IP) (*Identity, error) {
	serial := func() *big.Int {
		n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
		return n.Add(n, big.NewInt(1))
	}
	from := time.Now().Add(-24 * time.Hour)
	to := from.Add(820 * 24 * time.Hour) // iPhones refuse more than 825 days
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	var private []*net.IPNet
	for _, c := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		_, n, _ := net.ParseCIDR(c)
		private = append(private, n)
	}
	root := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "Kassett music on " + strings.TrimSuffix(host, ".local")},
		NotBefore: from, NotAfter: to, IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage:                    x509.KeyUsageCertSign,
		PermittedDNSDomainsCritical: true, PermittedDNSDomains: []string{host}, PermittedIPRanges: private,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey)
	if err != nil {
		return nil, err
	}
	if root, err = x509.ParseCertificate(rootDER); err != nil {
		return nil, err
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	leaf := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: host}, NotBefore: from, NotAfter: to,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, DNSNames: []string{host}, IPAddresses: ips,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &leafKey.PublicKey, rootKey)
	if err != nil {
		return nil, err
	}
	kb, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return nil, err
	}
	id := &Identity{Host: host, PhoneKey: randomID(16), Root: rootDER, Leaf: leafDER, LeafKey: kb, Until: to.Format("2006-01-02")}
	return id, id.use()
}

// lanIPs lists home network addresses, the one used for internet traffic first.
func lanIPs() []net.IP {
	var out []net.IP
	if c, err := net.Dial("udp4", "8.8.8.8:53"); err == nil { // sends nothing
		if a := c.LocalAddr().(*net.UDPAddr).IP.To4(); a.IsPrivate() {
			out = append(out, a)
		}
		c.Close()
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || o.Equal(n.IP)
		}
		if !dup {
			out = append(out, n.IP.To4())
		}
	}
	return out
}
