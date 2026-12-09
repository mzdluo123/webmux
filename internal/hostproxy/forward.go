package hostproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/forward"
	"github.com/rainchan/webmux/internal/transport"
)

const (
	forwardCookieName = "webmux_forward"
	forwardRoot       = "/forward/"
	forwardAuthSub    = "/forward/_auth"
)

type remoteForwardKey struct{}

type remoteForwardContext struct {
	host       *remoteHost
	port       int
	origin     string
	secure     bool
	downstream string
	authRetry  bool
}

func remoteForwardInfo(ctx context.Context) remoteForwardContext {
	info, _ := ctx.Value(remoteForwardKey{}).(remoteForwardContext)
	return info
}

func gatewayText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintln(w, text)
}

func (a *Aggregator) secureRequest(r *http.Request) bool {
	return r.TLS != nil || (a.public != nil && a.public.HostAllowed(r.Host))
}

func (a *Aggregator) gatewayOrigin(r *http.Request) string {
	if a.secureRequest(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func (a *Aggregator) originAllowed(r *http.Request) bool {
	return transport.OriginAllowed(a.cfg, a.public, r)
}

func (a *Aggregator) authRequired() bool {
	if a.authRequiredFn != nil {
		return a.authRequiredFn()
	}
	return a.cfg.Token != ""
}

func (a *Aggregator) serveForward(w http.ResponseWriter, r *http.Request, rh *remoteHost, subpath string) {
	if a.forward == nil {
		http.NotFound(w, r)
		return
	}
	if subpath == forwardAuthSub {
		a.redeemForward(w, r, rh)
		return
	}
	raw, _, _ := strings.Cut(strings.TrimPrefix(subpath, forwardRoot), "/")
	port, ok := parseForwardPort(raw)
	if subpath == "/forward" || !ok {
		http.NotFound(w, r)
		return
	}
	hostForwardPrefix := "/hosts/" + rh.cfg.ID + forwardRoot + raw
	if r.URL.Path == hostForwardPrefix {
		target := hostForwardPrefix + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}
	site := r.Header.Get("Sec-Fetch-Site")
	foreignSite := site != "" && site != "same-origin" && site != "none"
	if !a.forwardAuthorized(r) {
		if isForwardNavigation(r) {
			redirectRemoteForwardAuth(w, r, foreignSite)
			return
		}
		gatewayText(w, http.StatusUnauthorized, "需要重新认证端口转发。请从 WebMux 打开这个地址。")
		return
	}
	if !a.forwardSourceAllowed(r, site) || (foreignSite && !isForwardNavigation(r)) {
		gatewayText(w, http.StatusForbidden, "origin not allowed")
		return
	}
	if foreignSite {
		redirectRemoteForwardAuth(w, r, true)
		return
	}

	downstreamCookie, err := a.ensureDownstreamForwardCookie(r.Context(), rh, port, "")
	if err != nil {
		gatewayText(w, http.StatusBadGateway, fmt.Sprintf("远端主机 %s 的端口转发网关不可用。", rh.cfg.Name))
		return
	}

	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	w.Header().Del("Referrer-Policy")

	// Retry once on safe bodyless requests when the downstream host restarted
	// and invalidated its cached webmux_forward cookie.
	canRetry := (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		!strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	info := remoteForwardContext{
		host:       rh,
		port:       port,
		origin:     a.gatewayOrigin(r),
		secure:     a.secureRequest(r),
		downstream: downstreamCookie,
		authRetry:  canRetry && rh.cfg.Token != "",
	}
	reqCtx := context.WithValue(r.Context(), remoteForwardKey{}, info)
	if info.authRetry {
		probeWriter := &authRetryWriter{ResponseWriter: w}
		rh.forwardProxy.ServeHTTP(probeWriter, r.WithContext(reqCtx))
		if probeWriter.needRetry {
			freshCookie, refreshErr := a.ensureDownstreamForwardCookie(r.Context(), rh, port, downstreamCookie)
			if refreshErr != nil {
				gatewayText(w, http.StatusBadGateway, fmt.Sprintf("远端主机 %s 的端口转发认证刷新失败。", rh.cfg.Name))
				return
			}
			info.downstream = freshCookie
			info.authRetry = false
			rh.forwardProxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), remoteForwardKey{}, info)))
		}
		return
	}
	rh.forwardProxy.ServeHTTP(w, r.WithContext(reqCtx))
}

// authRetryWriter intercepts our sentinel error from ModifyResponse so a stale
// downstream cookie can be refreshed cleanly before any header reaches the browser.
// Unwrap preserves http.Flusher / ResponseController support for SSE and streaming.
type authRetryWriter struct {
	http.ResponseWriter
	needRetry bool
}

func (w *authRetryWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

var errDownstreamForwardAuthStale = errors.New("downstream forward cookie stale")

func (a *Aggregator) redeemForward(w http.ResponseWriter, r *http.Request, rh *remoteHost) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		gatewayText(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	site := r.Header.Get("Sec-Fetch-Site")
	if !a.forwardSourceAllowed(r, site) || (site != "" && site != "same-origin") {
		gatewayText(w, http.StatusForbidden, "origin not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		gatewayText(w, http.StatusBadRequest, "invalid form")
		return
	}
	cookiePath := "/hosts/" + rh.cfg.ID + forwardRoot
	next := r.PostForm.Get("next")
	if !validRemoteForwardNext(next, cookiePath) {
		gatewayText(w, http.StatusBadRequest, "invalid next path")
		return
	}
	credential, err := a.forward.Credentials().Redeem(r.PostForm.Get("code"))
	if err != nil {
		status := http.StatusInternalServerError
		msg := "internal error"
		if errors.Is(err, forward.ErrUnauthorized) {
			status = http.StatusUnauthorized
			msg = "转发认证已失效，请从 WebMux 重新打开。"
		}
		gatewayText(w, status, msg)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     forwardCookieName,
		Value:    credential.Value,
		Path:     cookiePath,
		MaxAge:   int(forward.CredentialTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   a.secureRequest(r),
	})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (a *Aggregator) forwardAuthorized(r *http.Request) bool {
	if transport.IsRelayOwner(r.Context()) {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "same-origin", "none":
			return true
		}
	} else if !a.authRequired() {
		return true
	}
	for _, c := range r.CookiesNamed(forwardCookieName) {
		if a.forward.Credentials().Valid(c.Value) {
			return true
		}
	}
	return false
}

func (a *Aggregator) forwardSourceAllowed(r *http.Request, site string) bool {
	origin := r.Header.Get("Origin")
	if origin != "" && !a.originAllowed(r) {
		return false
	}
	safe := (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions) &&
		!strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	return safe || origin != "" || site == "same-origin"
}

func (a *Aggregator) ensureDownstreamForwardCookie(ctx context.Context, rh *remoteHost, port int, staleCookie string) (string, error) {
	if rh.cfg.Token == "" {
		return "", nil
	}
	rh.cookieMu.Lock()
	defer rh.cookieMu.Unlock()
	if rh.forwardCookie != "" && rh.forwardCookie != staleCookie {
		return rh.forwardCookie, nil
	}
	cookie, err := a.mintDownstreamForwardCookie(ctx, rh, port)
	if err != nil {
		return "", err
	}
	rh.forwardCookie = cookie
	return cookie, nil
}

func (a *Aggregator) clearDownstreamForwardCookie(rh *remoteHost, stale string) {
	rh.cookieMu.Lock()
	if rh.forwardCookie == stale {
		rh.forwardCookie = ""
	}
	rh.cookieMu.Unlock()
}

func (a *Aggregator) mintDownstreamForwardCookie(ctx context.Context, rh *remoteHost, port int) (string, error) {
	targetOrigin := rh.target.Scheme + "://" + rh.target.Host
	ticketReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetOrigin+"/api/forwards/tickets", nil)
	if err != nil {
		return "", err
	}
	ticketReq.Header.Set("Authorization", "Bearer "+rh.cfg.Token)
	ticketReq.Header.Set("Origin", targetOrigin)
	ticketResp, err := rh.client.Do(ticketReq)
	if err != nil {
		return "", err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(ticketResp.Body, 4096))
		_ = ticketResp.Body.Close()
	}()
	if ticketResp.StatusCode != http.StatusCreated && ticketResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downstream ticket status %d", ticketResp.StatusCode)
	}
	var ticket contract.ForwardTicket
	if err := json.NewDecoder(io.LimitReader(ticketResp.Body, 4096)).Decode(&ticket); err != nil {
		return "", err
	}
	if ticket.Code == "" {
		return "", errors.New("empty downstream forward ticket")
	}

	form := url.Values{
		"code": {ticket.Code},
		"next": {fmt.Sprintf("/forward/%d/", port)},
	}
	redeemReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetOrigin+forwardAuthSub, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	redeemReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	redeemReq.Header.Set("Origin", targetOrigin)
	redeemReq.Header.Set("Sec-Fetch-Site", "same-origin")
	redeemResp, err := rh.client.Do(redeemReq)
	if err != nil {
		return "", err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(redeemResp.Body, 4096))
		_ = redeemResp.Body.Close()
	}()
	if redeemResp.StatusCode != http.StatusSeeOther {
		return "", fmt.Errorf("downstream redeem status %d", redeemResp.StatusCode)
	}
	for _, c := range redeemResp.Cookies() {
		if c.Name == forwardCookieName && c.Value != "" {
			return c.Value, nil
		}
	}
	return "", errors.New("downstream did not issue forward cookie")
}

func (a *Aggregator) newForwardProxy(rh *remoteHost) *httputil.ReverseProxy {
	hostPrefix := "/hosts/" + rh.cfg.ID
	targetOrigin := rh.target.Scheme + "://" + rh.target.Host
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			info := remoteForwardInfo(pr.In.Context())
			pr.Out.URL.Scheme = rh.target.Scheme
			pr.Out.URL.Host = rh.target.Host
			pr.Out.URL.Path = stripHostPath(pr.In.URL.Path, hostPrefix)
			if raw := pr.In.URL.RawPath; raw != "" && strings.HasPrefix(raw, hostPrefix+"/") {
				pr.Out.URL.RawPath = stripHostPath(raw, hostPrefix)
			} else {
				pr.Out.URL.RawPath = ""
			}
			pr.Out.Host = rh.target.Host
			pr.Out.Header.Del("X-WebMux-CSRF")
			pr.Out.Header.Del("Forwarded")
			pr.Out.Header.Set("X-WebMux-Host-Prefix", hostPrefix)
			for _, key := range sortedKeys(pr.Out.Header) {
				if strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
					pr.Out.Header.Del(key)
				}
			}
			stripWebMuxCookies(pr.Out.Header, true)
			if info.downstream != "" {
				appendCookie(pr.Out.Header, forwardCookieName+"="+info.downstream)
			}
			// Keep downstream Fetch Metadata and Origin aligned with loopback.
			if pr.Out.Header.Get("Sec-Fetch-Site") != "" {
				pr.Out.Header.Set("Sec-Fetch-Site", "same-origin")
			}
			if origin := pr.In.Header.Get("Origin"); origin != "" && sameAuthority(origin, pr.In.Host) {
				pr.Out.Header.Set("Origin", targetOrigin)
			}
			if referer := pr.In.Header.Get("Referer"); referer != "" {
				if u, err := url.Parse(referer); err == nil && strings.EqualFold(u.Host, pr.In.Host) {
					u.Scheme, u.Host = rh.target.Scheme, rh.target.Host
					u.Path = stripHostPath(u.Path, hostPrefix)
					pr.Out.Header.Set("Referer", u.String())
				}
			}
		},
		ModifyResponse: func(res *http.Response) error {
			info := remoteForwardInfo(res.Request.Context())
			if isDownstreamForwardAuthChallenge(res) {
				a.clearDownstreamForwardCookie(info.host, info.downstream)
				if info.authRetry {
					return errDownstreamForwardAuthStale
				}
			}
			res.Header.Del("Service-Worker-Allowed")
			portPrefix := "/forward/" + strconv.Itoa(info.port)
			if loc := res.Header.Get("Location"); loc != "" {
				res.Header.Set("Location", rewriteRemoteForwardLocation(loc, targetOrigin, portPrefix, hostPrefix))
			}
			if acao := res.Header.Get("Access-Control-Allow-Origin"); acao != "" && strings.EqualFold(acao, targetOrigin) {
				res.Header.Set("Access-Control-Allow-Origin", info.origin)
			}
			if cookies := res.Header.Values("Set-Cookie"); len(cookies) > 0 {
				res.Header.Del("Set-Cookie")
				for _, line := range cookies {
					if rewritten := rewriteRemoteForwardSetCookie(line, hostPrefix, portPrefix); rewritten != "" {
						res.Header.Add("Set-Cookie", rewritten)
					}
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errDownstreamForwardAuthStale) {
				if aw, ok := w.(*authRetryWriter); ok {
					aw.needRetry = true
					return
				}
			}
			if errors.Is(err, context.Canceled) {
				return
			}
			info := remoteForwardInfo(r.Context())
			gatewayText(w, http.StatusBadGateway, fmt.Sprintf("远端主机 %s 的端口 %d 没有可用的服务。", info.host.cfg.Name, info.port))
		},
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		Transport:     newLoopbackTransport(),
	}
}
