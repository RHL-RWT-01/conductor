package artifacts

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.ArtifactStore = (*S3Store)(nil)

// S3Config configures a pure-stdlib AWS SigV4 S3-compatible artifact store.
// Works with AWS S3, Cloudflare R2, MinIO, and GCS S3-interoperability endpoints.
type S3Config struct {
	Bucket          string
	Region          string
	Endpoint        string // optional custom endpoint (e.g. https://<acct>.r2.cloudflarestorage.com or https://storage.googleapis.com)
	Prefix          string // optional key prefix inside bucket (e.g. "conductor-artifacts")
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	HTTPClient      *http.Client
}

// S3Store implements contracts.ArtifactStore using AWS Signature Version 4 with zero extra dependencies.
type S3Store struct {
	bucket          string
	region          string
	endpoint        string
	prefix          string
	accessKeyID     string
	secretAccessKey string
	sessionToken    string
	client          *http.Client
	now             func() time.Time
}

func NewS3Store(cfg S3Config) (*S3Store, error) {
	bucket := strings.TrimSpace(cfg.Bucket)
	if bucket == "" {
		return nil, errors.New("S3 bucket is required")
	}
	accessKey := strings.TrimSpace(cfg.AccessKeyID)
	secretKey := strings.TrimSpace(cfg.SecretAccessKey)
	if accessKey == "" || secretKey == "" {
		return nil, errors.New("AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY are required for S3 artifact store")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://s3.%s.amazonaws.com", region)
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &S3Store{
		bucket:          bucket,
		region:          region,
		endpoint:        endpoint,
		prefix:          strings.Trim(strings.TrimSpace(cfg.Prefix), "/"),
		accessKeyID:     accessKey,
		secretAccessKey: secretKey,
		sessionToken:    strings.TrimSpace(cfg.SessionToken),
		client:          client,
		now:             func() time.Time { return time.Now().UTC() },
	}, nil
}

// NewStoreFromEnv initializes S3Store when FACTORY_S3_BUCKET is set, otherwise falls back to LocalStore.
func NewStoreFromEnv(localFallbackDir string) (contracts.ArtifactStore, string, error) {
	bucket := strings.TrimSpace(os.Getenv("FACTORY_S3_BUCKET"))
	if bucket != "" {
		st, err := NewS3Store(S3Config{
			Bucket:          bucket,
			Region:          firstNonEmpty(os.Getenv("FACTORY_S3_REGION"), os.Getenv("AWS_REGION"), "us-east-1"),
			Endpoint:        os.Getenv("FACTORY_S3_ENDPOINT"),
			Prefix:          os.Getenv("FACTORY_S3_PREFIX"),
			AccessKeyID:     firstNonEmpty(os.Getenv("FACTORY_S3_ACCESS_KEY_ID"), os.Getenv("AWS_ACCESS_KEY_ID")),
			SecretAccessKey: firstNonEmpty(os.Getenv("FACTORY_S3_SECRET_ACCESS_KEY"), os.Getenv("AWS_SECRET_ACCESS_KEY")),
			SessionToken:    os.Getenv("AWS_SESSION_TOKEN"),
		})
		if err != nil {
			return nil, "", err
		}
		return st, "s3://" + bucket, nil
	}
	local, err := NewLocalStore(localFallbackDir)
	if err != nil {
		return nil, "", err
	}
	return local, "local://" + localFallbackDir, nil
}

func (s *S3Store) Put(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	objKey, err := s.objectKey(key)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}

	req, err := s.newSignedRequest(ctx, http.MethodPut, objKey, data, contentType)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("S3 Put %s: %w", objKey, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("S3 Put %s failed (%d): %s", objKey, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return fmt.Sprintf("s3://%s/%s", s.bucket, objKey), nil
}

func (s *S3Store) Get(ctx context.Context, uri string) ([]byte, error) {
	objKey, err := s.keyFromURI(uri)
	if err != nil {
		return nil, err
	}
	req, err := s.newSignedRequest(ctx, http.MethodGet, objKey, nil, "")
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("S3 Get %s: %w", objKey, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("S3 Get %s failed (%d): %s", objKey, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

func (s *S3Store) Delete(ctx context.Context, uri string) error {
	objKey, err := s.keyFromURI(uri)
	if err != nil {
		return err
	}
	req, err := s.newSignedRequest(ctx, http.MethodDelete, objKey, nil, "")
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("S3 Delete %s: %w", objKey, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("S3 Delete %s failed (%d): %s", objKey, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (s *S3Store) objectKey(key string) (string, error) {
	cleaned := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(key)), "/")
	if cleaned == "" || cleaned == "." || strings.Contains(cleaned, "..") {
		return "", fmt.Errorf("invalid artifact key %q", key)
	}
	if s.prefix != "" {
		return s.prefix + "/" + cleaned, nil
	}
	return cleaned, nil
}

func (s *S3Store) keyFromURI(uri string) (string, error) {
	prefix := "s3://" + s.bucket + "/"
	if strings.HasPrefix(uri, prefix) {
		return strings.TrimPrefix(uri, prefix), nil
	}
	return s.objectKey(uri)
}

func (s *S3Store) newSignedRequest(
	ctx context.Context,
	method string,
	objKey string,
	body []byte,
	contentType string,
) (*http.Request, error) {
	// Path-style URL works universally across AWS S3, Cloudflare R2, MinIO, and GCS S3-interop.
	encodedKey := encodeS3Path(objKey)
	rawURL := fmt.Sprintf("%s/%s/%s", s.endpoint, url.PathEscape(s.bucket), encodedKey)
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parsing S3 URL: %w", err)
	}

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if len(body) > 0 {
		req.ContentLength = int64(len(body))
	}

	now := s.now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req.Header.Set("Host", parsed.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if s.sessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", s.sessionToken)
	}

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", parsed.Host, payloadHash, amzDate)
	if s.sessionToken != "" {
		signedHeaders = "host;x-amz-content-sha256;x-amz-date;x-amz-security-token"
		canonicalHeaders += fmt.Sprintf("x-amz-security-token:%s\n", s.sessionToken)
	}

	canonicalURI := parsed.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalReq := strings.Join([]string{
		method,
		canonicalURI,
		"", // canonical query string
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	signingKey := deriveSigV4Key(s.secretAccessKey, dateStamp, s.region, "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.accessKeyID, scope, signedHeaders, signature,
	)
	req.Header.Set("Authorization", authHeader)
	return req, nil
}

func encodeS3Path(key string) string {
	segs := strings.Split(key, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	return strings.Join(segs, "/")
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return mac.Sum(nil)
}

func deriveSigV4Key(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
