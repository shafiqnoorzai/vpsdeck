package integrations

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"
)

// RemoteConfig describes an off-site backup destination.
type RemoteConfig struct {
	Type       string // webdav or s3
	URL        string // WebDAV collection base URL or S3-compatible endpoint
	User       string // WebDAV username
	Password   string // WebDAV password
	Bucket     string // S3 bucket
	Region     string // S3 region
	AccessKey  string // S3 access key id
	SecretKey  string // S3 secret access key
	Prefix     string // remote folder/prefix (default vpsdeck)
	Encrypt    bool
	Passphrase string
}

var encMagic = []byte("VPSDECK-ENC1")

// EncryptBackup encrypts backup bytes with AES-256-GCM using a scrypt-derived key.
func EncryptBackup(data []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("encryption passphrase is empty")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(encMagic)+len(salt)+len(nonce)+len(data)+gcm.Overhead())
	out = append(out, encMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = gcm.Seal(out, nonce, data, nil)
	return out, nil
}

// DecryptBackup reverses EncryptBackup.
func DecryptBackup(data []byte, passphrase string) ([]byte, error) {
	header := len(encMagic) + 16 + 12
	if len(data) < header+16 || !bytes.HasPrefix(data, encMagic) {
		return nil, errors.New("not a VPSDeck encrypted backup")
	}
	salt := data[len(encMagic) : len(encMagic)+16]
	nonce := data[len(encMagic)+16 : header]
	key, err := scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, data[header:], nil)
	if err != nil {
		return nil, errors.New("could not decrypt backup (wrong passphrase or corrupt data)")
	}
	return plain, nil
}

func (c RemoteConfig) prefix() string {
	p := strings.Trim(strings.TrimSpace(c.Prefix), "/")
	if p == "" {
		p = "vpsdeck"
	}
	return p
}

// ValidateRemoteConfig checks the destination fields.
func ValidateRemoteConfig(c RemoteConfig) error {
	switch strings.ToLower(strings.TrimSpace(c.Type)) {
	case "webdav":
		u, err := url.Parse(strings.TrimSpace(c.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("WebDAV URL must be a valid http:// or https:// URL")
		}
	case "s3":
		u, err := url.Parse(strings.TrimSpace(c.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("S3 endpoint must be a valid http:// or https:// URL")
		}
		if strings.TrimSpace(c.Bucket) == "" || strings.TrimSpace(c.Region) == "" || strings.TrimSpace(c.AccessKey) == "" || strings.TrimSpace(c.SecretKey) == "" {
			return errors.New("S3 requires endpoint, bucket, region, access key and secret key")
		}
	default:
		return errors.New("remote backup type must be webdav or s3")
	}
	if c.Encrypt && c.Passphrase == "" {
		return errors.New("enter an encryption passphrase or turn encryption off")
	}
	return nil
}

func remoteClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return &http.Client{Timeout: 8 * time.Minute}
}

// UploadRemoteBackup encrypts (when enabled) and uploads one backup archive.
// It returns the object key/filename written on the remote destination.
func UploadRemoteBackup(ctx context.Context, client *http.Client, cfg RemoteConfig, filename string, data []byte) (string, error) {
	if err := ValidateRemoteConfig(cfg); err != nil {
		return "", err
	}
	payload := data
	key := filename
	if cfg.Encrypt {
		enc, err := EncryptBackup(data, cfg.Passphrase)
		if err != nil {
			return "", err
		}
		payload = enc
		key += ".enc"
	}
	key = cfg.prefix() + "/" + key
	client = remoteClient(client)
	switch strings.ToLower(strings.TrimSpace(cfg.Type)) {
	case "webdav":
		if err := uploadWebDAV(ctx, client, cfg, key, payload); err != nil {
			return "", err
		}
	case "s3":
		if err := uploadS3(ctx, client, cfg, key, payload); err != nil {
			return "", err
		}
	}
	return key, nil
}

func uploadWebDAV(ctx context.Context, client *http.Client, cfg RemoteConfig, key string, payload []byte) error {
	base := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	parts := strings.Split(key, "/")
	// Create missing collections along the prefix (not the file itself).
	for i := 0; i < len(parts)-1; i++ {
		u.Path = strings.TrimRight(u.Path, "/") + "/" + url.PathEscape(parts[i])
		req, err := http.NewRequestWithContext(ctx, "MKCOL", u.String(), nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(cfg.User, cfg.Password)
		req.Header.Set("User-Agent", "VPSDeck-backup")
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("WebDAV MKCOL failed: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		_ = resp.Body.Close()
		// 201 created, 405 already exists, 301/302 already a collection.
		if resp.StatusCode != 201 && resp.StatusCode != 405 && resp.StatusCode != 301 && resp.StatusCode != 302 {
			return fmt.Errorf("WebDAV MKCOL returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
	}
	target := base + "/" + encodePathSegments(parts)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.SetBasicAuth(cfg.User, cfg.Password)
	req.Header.Set("User-Agent", "VPSDeck-backup")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("WebDAV upload failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("WebDAV upload returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func encodePathSegments(parts []string) string {
	escaped := make([]string, len(parts))
	for i, p := range parts {
		escaped[i] = url.PathEscape(p)
	}
	return strings.Join(escaped, "/")
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// uploadS3 performs a path-style SigV4 PUT to an S3-compatible endpoint.
func uploadS3(ctx context.Context, client *http.Client, cfg RemoteConfig, key string, payload []byte) error {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	u, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	parts := append([]string{strings.Trim(cfg.Bucket, "/")}, strings.Split(key, "/")...)
	canonicalURI := "/" + encodePathSegments(parts)
	target := endpoint + canonicalURI
	payloadHash := sha256.Sum256(payload)
	payloadHex := hex.EncodeToString(payloadHash[:])
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}
	host := u.Host
	canonicalHeaders := "content-type:application/octet-stream\n" +
		"host:" + host + "\n" +
		"x-amz-content-sha256:" + payloadHex + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := "PUT\n" + canonicalURI + "\n\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHex
	reqHash := sha256.Sum256([]byte(canonicalRequest))
	scope := dateStamp + "/" + region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(reqHash[:])
	kDate := hmacSHA256([]byte("AWS4"+cfg.SecretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))
	auth := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", cfg.AccessKey, scope, signedHeaders, signature)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Amz-Content-Sha256", payloadHex)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("Authorization", auth)
	req.Header.Set("User-Agent", "VPSDeck-backup")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("S3 upload failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 800))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("S3 upload returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// SortHeaderKeys is a helper for canonical header tests.
func sortHeaderKeys(headers map[string]string) []string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
