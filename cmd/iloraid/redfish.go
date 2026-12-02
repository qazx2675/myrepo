package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	StatusOK          = "OK"
	StatusUnreachable = "UNREACHABLE"
	StatusTimeout     = "TIMEOUT"
	StatusAuthFail    = "AUTH_FAIL"
	StatusBMCError    = "BMC_ERROR"
	StatusHTTPError   = "HTTP_ERROR"
)

const maxRespBody = 16 << 20 // 16MB

type RFError struct {
	Status string
	HTTP   int
	Detail string
}

func (e *RFError) Error() string {
	if e.HTTP != 0 {
		return fmt.Sprintf("%s (HTTP %d): %s", e.Status, e.HTTP, e.Detail)
	}
	return fmt.Sprintf("%s: %s", e.Status, e.Detail)
}

type Client struct {
	host         string
	baseURL      string
	user         string
	pass         string
	reqTimeout   time.Duration
	writeTimeout time.Duration
	transport    *http.Transport
	httpClient   *http.Client
	token        string
	sessionURI   string
	useBasic     bool
	loggedIn     bool
}

func formatBaseURL(host string) string {
	h := strings.TrimSpace(host)
	if strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "http://") {
		return strings.TrimRight(h, "/")
	}
	// IPv6 literal without brackets or host:port
	if strings.Count(h, ":") > 1 && !strings.HasPrefix(h, "[") {
		return "https://[" + h + "]"
	}
	return "https://" + h
}

func NewClient(host, user, pass string, dialTimeout, reqTimeout, writeTimeout time.Duration) *Client {
	if dialTimeout <= 0 {
		dialTimeout = 4 * time.Second
	}
	if reqTimeout <= 0 {
		reqTimeout = 15 * time.Second
	}
	if writeTimeout <= 0 {
		writeTimeout = 30 * time.Second
	}
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 15 * time.Second,
	}
	tr := &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: dialTimeout,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // 관리망 iLO 사설 인증서 허용
			MinVersion:         tls.VersionTLS12,
		},
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: reqTimeout,
		DisableKeepAlives:     false,
	}
	return &Client{
		host:         host,
		baseURL:      formatBaseURL(host),
		user:         user,
		pass:         pass,
		reqTimeout:   reqTimeout,
		writeTimeout: writeTimeout,
		transport:    tr,
		httpClient: &http.Client{
			Transport: tr,
		},
	}
}

func (c *Client) redact(s string) string {
	if c.pass != "" {
		s = strings.ReplaceAll(s, c.pass, "***")
	}
	if c.token != "" {
		s = strings.ReplaceAll(s, c.token, "***")
	}
	return s
}

func (c *Client) classifyTransportErr(err error) *RFError {
	msg := c.redact(err.Error())
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &RFError{Status: StatusTimeout, Detail: msg}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &RFError{Status: StatusTimeout, Detail: msg}
	}
	return &RFError{Status: StatusUnreachable, Detail: msg}
}

func extractRedfishErrDetail(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(body, &obj); err == nil {
		if errObj, ok := obj["error"].(map[string]interface{}); ok {
			if msgs, ok := errObj["@Message.ExtendedInfo"].([]interface{}); ok && len(msgs) > 0 {
				var parts []string
				for _, m := range msgs {
					if mm, ok := m.(map[string]interface{}); ok {
						if s, ok := mm["Message"].(string); ok && s != "" {
							parts = append(parts, s)
						} else if s, ok := mm["MessageId"].(string); ok && s != "" {
							parts = append(parts, s)
						}
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, "; ")
				}
			}
			if s, ok := errObj["message"].(string); ok && s != "" {
				return s
			}
		}
	}
	s := strings.TrimSpace(string(body))
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 220 {
		return s[:220] + "..."
	}
	return s
}

func (c *Client) doRaw(ctx context.Context, method, uri string, payload interface{}, timeout time.Duration, skipAuth bool) (int, []byte, http.Header, error) {
	if !strings.HasPrefix(uri, "/") && !strings.HasPrefix(uri, "http") {
		uri = "/" + uri
	}
	fullURL := uri
	if !strings.HasPrefix(uri, "http") {
		fullURL = c.baseURL + uri
	}

	var bodyBytes []byte
	if payload != nil {
		switch v := payload.(type) {
		case []byte:
			bodyBytes = v
		default:
			b, err := json.Marshal(v)
			if err != nil {
				return 0, nil, nil, err
			}
			bodyBytes = b
		}
	}

	attempts := 1
	if method == http.MethodGet {
		attempts = 2
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, nil, nil, c.classifyTransportErr(ctx.Err())
			case <-time.After(300 * time.Millisecond):
			}
		}

		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		var bodyReader io.Reader
		if bodyBytes != nil {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, fullURL, bodyReader)
		if err != nil {
			cancel()
			return 0, nil, nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("OData-Version", "4.0")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if !skipAuth {
			if c.token != "" {
				req.Header.Set("X-Auth-Token", c.token)
			} else if c.useBasic {
				req.SetBasicAuth(c.user, c.pass)
			}
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			cancel()
			rfErr := c.classifyTransportErr(err)
			lastErr = rfErr
			if attempt+1 < attempts && rfErr.Status != StatusTimeout {
				continue
			}
			return 0, nil, nil, rfErr
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRespBody))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			rfErr := c.classifyTransportErr(readErr)
			lastErr = rfErr
			if attempt+1 < attempts {
				continue
			}
			return resp.StatusCode, nil, resp.Header, rfErr
		}

		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			detail := extractRedfishErrDetail(respBody)
			if detail == "" {
				detail = "인증 실패 (ID/비밀번호 또는 권한 확인)"
			}
			return resp.StatusCode, respBody, resp.Header, &RFError{
				Status: StatusAuthFail,
				HTTP:   resp.StatusCode,
				Detail: c.redact(detail),
			}
		}
		if resp.StatusCode >= 500 {
			detail := extractRedfishErrDetail(respBody)
			if detail == "" {
				detail = http.StatusText(resp.StatusCode)
			}
			rfErr := &RFError{
				Status: StatusBMCError,
				HTTP:   resp.StatusCode,
				Detail: c.redact(detail),
			}
			lastErr = rfErr
			if attempt+1 < attempts && (resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 504) {
				continue
			}
			return resp.StatusCode, respBody, resp.Header, rfErr
		}
		if resp.StatusCode >= 400 {
			detail := extractRedfishErrDetail(respBody)
			if detail == "" {
				detail = http.StatusText(resp.StatusCode)
			}
			return resp.StatusCode, respBody, resp.Header, &RFError{
				Status: StatusHTTPError,
				HTTP:   resp.StatusCode,
				Detail: c.redact(detail),
			}
		}
		return resp.StatusCode, respBody, resp.Header, nil
	}
	return 0, nil, nil, lastErr
}

func (c *Client) Login(ctx context.Context) error {
	payload := map[string]string{
		"UserName": c.user,
		"Password": c.pass,
	}
	status, body, hdr, err := c.doRaw(ctx, http.MethodPost, "/redfish/v1/SessionService/Sessions", payload, c.reqTimeout, true)
	if err == nil && (status == 200 || status == 201 || status == 202 || status == 204) {
		tok := strings.TrimSpace(hdr.Get("X-Auth-Token"))
		loc := strings.TrimSpace(hdr.Get("Location"))
		if loc == "" && len(body) > 0 {
			var m map[string]interface{}
			if json.Unmarshal(body, &m) == nil {
				if id, ok := m["@odata.id"].(string); ok {
					loc = id
				}
			}
		}
		if tok != "" {
			c.token = tok
			if strings.HasPrefix(loc, "http") {
				if idx := strings.Index(loc, "/redfish/"); idx >= 0 {
					loc = loc[idx:]
				}
			}
			c.sessionURI = loc
			c.loggedIn = true
			return nil
		}
	}

	var rfErr *RFError
	if errors.As(err, &rfErr) {
		if rfErr.Status == StatusAuthFail || rfErr.Status == StatusUnreachable || rfErr.Status == StatusTimeout {
			return rfErr
		}
	}

	// 세션 생성 불가(세션 포화/미지원 등) 시 Basic Auth 폴백 후 /redfish/v1/Systems/1 로 인증 검증
	c.useBasic = true
	_, _, _, verifyErr := c.doRaw(ctx, http.MethodGet, "/redfish/v1/Systems/1", nil, c.reqTimeout, false)
	if verifyErr != nil {
		return verifyErr
	}
	c.loggedIn = true
	return nil
}

func (c *Client) Close() {
	if c.token != "" && c.sessionURI != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _, _, _ = c.doRaw(ctx, http.MethodDelete, c.sessionURI, nil, 3*time.Second, false)
		cancel()
		c.token = ""
		c.sessionURI = ""
	}
	c.loggedIn = false
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}

func (c *Client) GetJSON(ctx context.Context, uri string) ([]byte, error) {
	_, body, _, err := c.doRaw(ctx, http.MethodGet, uri, nil, c.reqTimeout, false)
	return body, err
}

func (c *Client) PutJSON(ctx context.Context, uri string, payload interface{}) (int, []byte, error) {
	st, body, _, err := c.doRaw(ctx, http.MethodPut, uri, payload, c.writeTimeout, false)
	return st, body, err
}

func (c *Client) PostJSON(ctx context.Context, uri string, payload interface{}) (int, []byte, error) {
	st, body, _, err := c.doRaw(ctx, http.MethodPost, uri, payload, c.writeTimeout, false)
	return st, body, err
}

func (c *Client) Delete(ctx context.Context, uri string) (int, []byte, error) {
	st, body, _, err := c.doRaw(ctx, http.MethodDelete, uri, nil, c.writeTimeout, false)
	return st, body, err
}

func looksExpandedMember(raw json.RawMessage) bool {
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return false
	}
	// 단순 {"@odata.id": "..."} 참조만 온 경우 비확장으로 판정
	for k := range m {
		if k != "@odata.id" && k != "@odata.etag" {
			return true
		}
	}
	return false
}

// GetExpandedMembers 는 ?$expand=.($levels=1) 로 컬렉션 멤버를 1회 요청으로 조회하고,
// iLO 펌웨어가 $expand 를 미지원하거나 참조만 돌려주면 동일 Keep-Alive 커넥션으로 개별 GET 폴백한다.
func (c *Client) GetExpandedMembers(ctx context.Context, collectionURI string) ([]json.RawMessage, error) {
	sep := "?"
	if strings.Contains(collectionURI, "?") {
		sep = "&"
	}
	expandURI := collectionURI + sep + "$expand=.($levels=1)"
	if body, err := c.GetJSON(ctx, expandURI); err == nil {
		var coll struct {
			Members []json.RawMessage `json:"Members"`
		}
		if json.Unmarshal(body, &coll) == nil {
			if len(coll.Members) == 0 {
				return nil, nil
			}
			allExpanded := true
			for _, m := range coll.Members {
				if !looksExpandedMember(m) {
					allExpanded = false
					break
				}
			}
			if allExpanded {
				return coll.Members, nil
			}
		}
	}

	// Fallback: GET collection + individual members over Keep-Alive
	body, err := c.GetJSON(ctx, collectionURI)
	if err != nil {
		return nil, err
	}
	var coll struct {
		Members []struct {
			ODataID string `json:"@odata.id"`
		} `json:"Members"`
	}
	if err := json.Unmarshal(body, &coll); err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, 0, len(coll.Members))
	for _, m := range coll.Members {
		if m.ODataID == "" {
			continue
		}
		itemBody, itemErr := c.GetJSON(ctx, m.ODataID)
		if itemErr != nil {
			continue
		}
		out = append(out, json.RawMessage(itemBody))
	}
	return out, nil
}
