//go:build linux && cgo && webmux_pam

package main

/*
#cgo LDFLAGS: -lpam
#define _DEFAULT_SOURCE
#include <security/pam_appl.h>
#include <stdlib.h>
#include <string.h>
#include <linux/close_range.h>
#include <sys/syscall.h>
#include <unistd.h>

static int wm_fd_cloexec(void) {
#if defined(SYS_close_range) && defined(CLOSE_RANGE_CLOEXEC)
	return (int)syscall(SYS_close_range, 3U, ~0U, CLOSE_RANGE_CLOEXEC);
#else
	return -1;
#endif
}

typedef struct {
	pam_handle_t *pam;
	char *secret;
	int used;
	int cred;
	int session;
	int last;
} wm_pam;

static void forget(char **s) {
	if (*s != NULL) {
		explicit_bzero(*s, strlen(*s));
		free(*s);
		*s = NULL;
	}
}

static int converse(int n,const struct pam_message **m,struct pam_response **out,void *p) {
	wm_pam *h = p;
	if (n <= 0 || n > 16 || m == NULL || out == NULL) return PAM_CONV_ERR;
	struct pam_response *r = calloc((size_t)n,sizeof(*r));
	if (r == NULL) return PAM_BUF_ERR;
	for (int i=0;i<n;i++) {
		if (m[i] == NULL) goto reject;
		switch (m[i]->msg_style) {
		case PAM_TEXT_INFO:
		case PAM_ERROR_MSG:
			break;
		case PAM_PROMPT_ECHO_OFF:
			if (h->secret == NULL || h->used) goto reject;
			r[i].resp = strdup(h->secret);
			if (r[i].resp == NULL) goto reject;
			h->used=1;
			break;
		default:
			goto reject;
		}
	}
	*out=r;
	return PAM_SUCCESS;
reject:
	for (int i=0;i<n;i++) forget(&r[i].resp);
	free(r);
	return PAM_CONV_ERR;
}

static void wm_pam_close(wm_pam *h) {
	if (h == NULL) return;
	forget(&h->secret);
	if (h->pam != NULL) {
		if (h->session) pam_close_session(h->pam, PAM_SILENT);
		if (h->cred) pam_setcred(h->pam, PAM_DELETE_CRED | PAM_SILENT);
		pam_end(h->pam,h->last);
	}
	explicit_bzero(h,sizeof(*h));
	free(h);
}

static wm_pam *wm_pam_start(const char *name,const char *ip,const char *pass,int password) {
	wm_pam *h=calloc(1,sizeof(*h));
	if (h == NULL) return NULL;
	if (password) {
		if (pass == NULL || (h->secret=strdup(pass)) == NULL) goto reject;
	}
	struct pam_conv conv={.conv=converse,.appdata_ptr=h};
	h->last=pam_start("webmux",name,&conv,&h->pam);
	if (h->last != PAM_SUCCESS) { h->pam=NULL; goto reject; }
	if (ip[0] != '\0') {
		h->last=pam_set_item(h->pam, PAM_RHOST, ip);
		if (h->last != PAM_SUCCESS) goto reject;
	}
	if (password) {
		h->last=pam_authenticate(h->pam, PAM_DISALLOW_NULL_AUTHTOK);
		forget(&h->secret);
		if (h->last != PAM_SUCCESS) goto reject;
	}
	h->last=pam_acct_mgmt(h->pam, PAM_DISALLOW_NULL_AUTHTOK);
	if (h->last != PAM_SUCCESS) goto reject;
	return h;
reject:
	wm_pam_close(h);
	return NULL;
}

static const char *wm_pam_username(wm_pam *h) {
	const void *u=NULL;
	if (pam_get_item(h->pam,PAM_USER,&u)!=PAM_SUCCESS) return NULL;
	return u;
}

static int wm_pam_open(wm_pam *h) {
	h->last=pam_setcred(h->pam,PAM_ESTABLISH_CRED);
	if (h->last!=PAM_SUCCESS) return h->last;
	h->cred=1;
	h->last=pam_open_session(h->pam,0);
	if (h->last==PAM_SUCCESS) h->session=1;
	return h->last;
}
*/
import "C"

import "unsafe"

type pamSession struct{ h *C.wm_pam }

func pamAvailable() bool    { return true }
func markExternalFDs() bool { return C.wm_fd_cloexec() == 0 }

func startPAM(user, ip, mode string, pass *string) (*pamSession, error) {
	u, a := C.CString(user), C.CString(ip)
	defer C.free(unsafe.Pointer(u))
	defer C.free(unsafe.Pointer(a))
	var cpass *C.char
	password := C.int(0)
	if mode == "pam" {
		if pass == nil {
			return nil, denied
		}
		cpass = C.CString(*pass)
		defer C.forget(&cpass)
		password = 1
	} else if mode != "oidc" && mode != "account" {
		return nil, denied
	}
	h := C.wm_pam_start(u, a, cpass, password)
	if h == nil {
		return nil, denied
	}
	return &pamSession{h: h}, nil
}
func (p *pamSession) username() string { return C.GoString(C.wm_pam_username(p.h)) }
func (p *pamSession) open() error {
	if C.wm_pam_open(p.h) != C.PAM_SUCCESS {
		return denied
	}
	return nil
}
func (p *pamSession) close() { C.wm_pam_close(p.h) }
