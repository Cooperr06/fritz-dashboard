package fritz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxSOAPResponseBytes = 10 << 20 // 10 MiB safety cap

// SOAPFaultError represents a structured SOAP / UPnP fault returned by the FRITZ!Box.
type SOAPFaultError struct {
	HTTPStatus           int
	FaultCode            string
	FaultString          string
	UPnPErrorCode        int
	UPnPErrorDescription string
}

func (e *SOAPFaultError) Error() string {
	if e.UPnPErrorCode != 0 {
		return fmt.Sprintf("fritz: SOAP fault (HTTP %d, UPnP %d): %s", e.HTTPStatus, e.UPnPErrorCode, e.UPnPErrorDescription)
	}
	return fmt.Sprintf("fritz: SOAP fault (HTTP %d, %s): %s", e.HTTPStatus, e.FaultCode, e.FaultString)
}

// IsUPnPError reports whether err wraps a *SOAPFaultError with the given UPnP error code.
func IsUPnPError(err error, code int) bool {
	var fault *SOAPFaultError
	if errors.As(err, &fault) {
		return fault.UPnPErrorCode == code
	}
	return false
}

// SOAPArg represents an ordered input argument for a SOAP action.
type SOAPArg struct {
	Name  string
	Value string
}

// TLSConfig builds a TLS configuration with optional constant-time SHA-256 leaf pinning.
// When fingerprintHex is non-empty, certificate pinning is always enforced regardless of skipVerify.
func TLSConfig(fingerprintHex string, skipVerify bool) *tls.Config {
	fp := strings.ToLower(strings.TrimSpace(fingerprintHex))
	if fp == "" {
		return &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: skipVerify,
		}
	}
	expectedBytes, err := hex.DecodeString(fp)
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // Verified strictly by VerifyPeerCertificate below.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if err != nil || len(expectedBytes) != sha256.Size {
				return errors.New("fritz: invalid configured TLS fingerprint")
			}
			if len(rawCerts) == 0 {
				return errors.New("fritz: server presented no TLS certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			if subtle.ConstantTimeCompare(sum[:], expectedBytes) != 1 {
				return errors.New("fritz: TLS leaf certificate SHA-256 fingerprint mismatch")
			}
			return nil
		},
	}
}

// TR064Client performs strictly allowlisted, Digest-authenticated TR-064 SOAP calls over HTTPS.
type TR064Client struct {
	host       string
	port       int
	baseURL    string
	digest     *digestClient
	httpClient *http.Client
	fetcher    *http.Client
}

// NewTR064Client constructs a new TR-064 client with optional leaf certificate pinning.
func NewTR064Client(host string, port int, user, pass, tlsFingerprint string, skipVerify bool, timeout time.Duration) *TR064Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tlsCfg := TLSConfig(tlsFingerprint, skipVerify)
	tr := &http.Transport{
		TLSClientConfig:     tlsCfg,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
	}
	hc := &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	baseURL := fmt.Sprintf("https://%s:%d", formatHostForURL(host), port)
	c := &TR064Client{
		host:       host,
		port:       port,
		baseURL:    baseURL,
		digest:     newDigestClient(hc, user, pass),
		httpClient: hc,
	}
	c.fetcher = newSSRFGuardedClient(tr, newFetchPolicy(host, "https", port, 49000, ""), timeout)
	return c
}

// SetFetchPolicy configures optional extra allowed IGD and WebUI ports/schemes
// used when validating secondary FetchPath URLs (such as calllist.lua).
func (c *TR064Client) SetFetchPolicy(igdPort int, webUIURL string) {
	policy := newFetchPolicy(c.host, "https", c.port, igdPort, webUIURL)
	c.fetcher = newSSRFGuardedClient(c.httpClient.Transport, policy, c.httpClient.Timeout)
}

// Call executes an allowlisted read-only TR-064 SOAP action and returns direct child response fields.
func (c *TR064Client) Call(ctx context.Context, controlURL, serviceType, action string, args ...SOAPArg) (map[string]string, error) {
	if !IsAllowedTR064(serviceType, action) {
		return nil, fmt.Errorf("%w: %s#%s", ErrActionNotAllowed, serviceType, action)
	}
	if !strings.HasPrefix(controlURL, "/") {
		controlURL = "/" + controlURL
	}

	body := buildSOAPEnvelope(serviceType, action, args)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+controlURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", fmt.Sprintf(`"%s#%s"`, serviceType, action))

	resp, err := c.digest.do(req, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	return parseSOAPResponse(resp, action)
}

// IGDClient performs strictly allowlisted, unauthenticated UPnP IGD/IGD2 SOAP calls over HTTP.
type IGDClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewIGDClient constructs a new UPnP IGD/IGD2 client.
func NewIGDClient(host string, port int, timeout time.Duration) *IGDClient {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	tr := &http.Transport{
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
	}
	return &IGDClient{
		baseURL: fmt.Sprintf("http://%s:%d", formatHostForURL(host), port),
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Call executes an allowlisted read-only UPnP IGD/IGD2 SOAP action.
func (c *IGDClient) Call(ctx context.Context, controlURL, serviceType, action string, args ...SOAPArg) (map[string]string, error) {
	if !IsAllowedIGD(serviceType, action) {
		return nil, fmt.Errorf("%w: %s#%s", ErrActionNotAllowed, serviceType, action)
	}
	if !strings.HasPrefix(controlURL, "/") {
		controlURL = "/" + controlURL
	}

	body := buildSOAPEnvelope(serviceType, action, args)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+controlURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", fmt.Sprintf(`"%s#%s"`, serviceType, action))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	return parseSOAPResponse(resp, action)
}

func buildSOAPEnvelope(serviceType, action string, args []SOAPArg) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	b.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	b.WriteString(`<s:Body>`)
	b.WriteString(`<u:`)
	b.WriteString(action)
	b.WriteString(` xmlns:u="`)
	_ = xml.EscapeText(&b, []byte(serviceType))
	b.WriteString(`">`)
	for _, arg := range args {
		b.WriteString(`<`)
		b.WriteString(arg.Name)
		b.WriteString(`>`)
		_ = xml.EscapeText(&b, []byte(arg.Value))
		b.WriteString(`</`)
		b.WriteString(arg.Name)
		b.WriteString(`>`)
	}
	b.WriteString(`</u:`)
	b.WriteString(action)
	b.WriteString(`>`)
	b.WriteString(`</s:Body></s:Envelope>`)
	return []byte(b.String())
}

func readLimitedBody(r io.Reader, maxBytes int64, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("fritz: read %s response: %w", label, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("fritz: %s response exceeds limit of %d bytes", label, maxBytes)
	}
	return data, nil
}

func parseSOAPResponse(resp *http.Response, action string) (map[string]string, error) {
	data, err := readLimitedBody(resp.Body, maxSOAPResponseBytes, "SOAP")
	if err != nil {
		return nil, err
	}

	if fault := extractSOAPFault(data, resp.StatusCode); fault != nil {
		return nil, fault
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fritz: unexpected HTTP status %d for action %s", resp.StatusCode, action)
	}

	return extractSOAPFields(data, action+"Response")
}

func extractSOAPFault(data []byte, statusCode int) *SOAPFaultError {
	dec := NewXMLDecoder(bytes.NewReader(data))
	inFault := false
	faultDepth := 0
	var fault *SOAPFaultError
	currentElem := ""
	var textBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if name == "fault" {
				inFault = true
				faultDepth = 1
				fault = &SOAPFaultError{HTTPStatus: statusCode}
				continue
			}
			if inFault {
				faultDepth++
				currentElem = name
				textBuf.Reset()
			}
		case xml.CharData:
			if inFault && currentElem != "" {
				textBuf.Write(t)
			}
		case xml.EndElement:
			if !inFault {
				continue
			}
			name := strings.ToLower(t.Name.Local)
			val := strings.TrimSpace(textBuf.String())
			switch currentElem {
			case "faultcode":
				fault.FaultCode = val
			case "faultstring":
				fault.FaultString = val
			case "errorcode":
				if code, err := strconv.Atoi(val); err == nil {
					fault.UPnPErrorCode = code
				}
			case "errordescription":
				fault.UPnPErrorDescription = val
			}
			currentElem = ""
			textBuf.Reset()
			faultDepth--
			if name == "fault" || faultDepth == 0 {
				return fault
			}
		}
	}
	return fault
}

// extractSOAPFields extracts the direct child elements inside <*:<responseLocalName>>.
func extractSOAPFields(data []byte, responseLocalName string) (map[string]string, error) {
	fields := make(map[string]string)
	dec := NewXMLDecoder(bytes.NewReader(data))
	inResponse := false
	depth := 0
	childName := ""
	var textBuf strings.Builder

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("fritz: decode SOAP XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if !inResponse {
				if t.Name.Local == responseLocalName {
					inResponse = true
					depth = 0
				}
				continue
			}
			depth++
			if depth == 1 {
				childName = t.Name.Local
				textBuf.Reset()
			}
		case xml.CharData:
			if inResponse && depth == 1 {
				textBuf.Write(t)
			}
		case xml.EndElement:
			if !inResponse {
				continue
			}
			if depth == 0 && t.Name.Local == responseLocalName {
				return fields, nil
			}
			if depth == 1 && childName != "" {
				fields[childName] = strings.TrimSpace(textBuf.String())
				childName = ""
				textBuf.Reset()
			}
			depth--
		}
	}
	return fields, nil
}
