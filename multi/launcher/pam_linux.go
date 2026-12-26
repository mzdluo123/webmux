//go:build linux && cgo && webmux_pam

package launcher

/*
#cgo LDFLAGS: -ldl
#define _DEFAULT_SOURCE
#include <security/pam_appl.h>
#include <dlfcn.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#if __has_include(<linux/close_range.h>)
#include <linux/close_range.h>
#endif
#include <sys/syscall.h>
#include <unistd.h>


// No ELF dependency on libpam. Resolve the distro Linux-PAM ABI only when the
// launcher is selected. The systemd packaged privileged service clears loader
// override environment and runs solely a root-owned executable.
static pthread_once_t wm_pam_once = PTHREAD_ONCE_INIT;
static int wm_pam_loaded;
static __typeof__(&pam_start) wm_pam_start_fn;
static __typeof__(&pam_end) wm_pam_end_fn;
static __typeof__(&pam_set_item) wm_pam_set_item_fn;
static __typeof__(&pam_get_item) wm_pam_get_item_fn;
static __typeof__(&pam_authenticate) wm_pam_authenticate_fn;
static __typeof__(&pam_acct_mgmt) wm_pam_acct_mgmt_fn;
static __typeof__(&pam_setcred) wm_pam_setcred_fn;
static __typeof__(&pam_open_session) wm_pam_open_session_fn;
static __typeof__(&pam_close_session) wm_pam_close_session_fn;
static void wm_load_pam(void) {
    void *lib = dlopen("libpam.so.0", RTLD_NOW | RTLD_LOCAL);
    if (!lib) return;
    wm_pam_start_fn = (__typeof__(&pam_start))dlsym(lib, "pam_start");
    if (!wm_pam_start_fn) goto missing;
    wm_pam_end_fn = (__typeof__(&pam_end))dlsym(lib, "pam_end");
    if (!wm_pam_end_fn) goto missing;
    wm_pam_set_item_fn = (__typeof__(&pam_set_item))dlsym(lib, "pam_set_item");
    if (!wm_pam_set_item_fn) goto missing;
    wm_pam_get_item_fn = (__typeof__(&pam_get_item))dlsym(lib, "pam_get_item");
    if (!wm_pam_get_item_fn) goto missing;
    wm_pam_authenticate_fn = (__typeof__(&pam_authenticate))dlsym(lib, "pam_authenticate");
    if (!wm_pam_authenticate_fn) goto missing;
    wm_pam_acct_mgmt_fn = (__typeof__(&pam_acct_mgmt))dlsym(lib, "pam_acct_mgmt");
    if (!wm_pam_acct_mgmt_fn) goto missing;
    wm_pam_setcred_fn = (__typeof__(&pam_setcred))dlsym(lib, "pam_setcred");
    if (!wm_pam_setcred_fn) goto missing;
    wm_pam_open_session_fn = (__typeof__(&pam_open_session))dlsym(lib, "pam_open_session");
    if (!wm_pam_open_session_fn) goto missing;
    wm_pam_close_session_fn = (__typeof__(&pam_close_session))dlsym(lib, "pam_close_session");
    if (!wm_pam_close_session_fn) goto missing;
    wm_pam_loaded = 1;
    return;
missing:
    dlclose(lib);
}
static int wm_pam_available(void) {
    return pthread_once(&wm_pam_once, wm_load_pam) == 0 && wm_pam_loaded;
}

static int wm_fd_cloexec(void) {
#if defined(SYS_close_range) && defined(CLOSE_RANGE_CLOEXEC)
	if (syscall(SYS_close_range, 3U, ~0U, CLOSE_RANGE_CLOEXEC) == 0) return 0;
    if (errno != ENOSYS && errno != EINVAL) return -1;
#endif
    DIR *dir = opendir("/proc/self/fd");
    if (!dir) return -1;
    for (;;) {
        errno = 0;
        struct dirent *ent = readdir(dir);
        if (!ent) {
            int failed = errno;
            return closedir(dir) == 0 && !failed ? 0 : -1;
        }
        char *end;
        long fd = strtol(ent->d_name, &end, 10);
        if (*end || fd < 3 || fd == dirfd(dir)) continue;
        if (fcntl((int)fd, F_SETFD, FD_CLOEXEC) < 0 && errno != EBADF) {
            closedir(dir);
            return -1;
        }
    }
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
		if (h->session) wm_pam_close_session_fn(h->pam, PAM_SILENT);
		if (h->cred) wm_pam_setcred_fn(h->pam, PAM_DELETE_CRED | PAM_SILENT);
		wm_pam_end_fn(h->pam,h->last);
	}
	explicit_bzero(h,sizeof(*h));
	free(h);
}

static wm_pam *wm_pam_start(const char *name,const char *ip,const char *pass,int password) {
	wm_pam *h=calloc(1,sizeof(*h));
	if (h == NULL) return NULL;
	if (!wm_pam_available()) { free(h); return NULL; }
	if (password) {
		if (pass == NULL || (h->secret=strdup(pass)) == NULL) goto reject;
	}
	struct pam_conv conv={.conv=converse,.appdata_ptr=h};
	h->last=wm_pam_start_fn("webmux",name,&conv,&h->pam);
	if (h->last != PAM_SUCCESS) { h->pam=NULL; goto reject; }
	if (ip[0] != '\0') {
		h->last=wm_pam_set_item_fn(h->pam, PAM_RHOST, ip);
		if (h->last != PAM_SUCCESS) goto reject;
	}
	if (password) {
		h->last=wm_pam_authenticate_fn(h->pam, PAM_DISALLOW_NULL_AUTHTOK);
		forget(&h->secret);
		if (h->last != PAM_SUCCESS) goto reject;
	}
	h->last=wm_pam_acct_mgmt_fn(h->pam, PAM_DISALLOW_NULL_AUTHTOK);
	if (h->last != PAM_SUCCESS) goto reject;
	return h;
reject:
	wm_pam_close(h);
	return NULL;
}

static const char *wm_pam_username(wm_pam *h) {
	const void *u=NULL;
	if (wm_pam_get_item_fn(h->pam,PAM_USER,&u)!=PAM_SUCCESS) return NULL;
	return u;
}

static int wm_pam_open(wm_pam *h) {
	h->last=wm_pam_setcred_fn(h->pam,PAM_ESTABLISH_CRED);
	if (h->last!=PAM_SUCCESS) return h->last;
	h->cred=1;
	h->last=wm_pam_open_session_fn(h->pam,0);
	if (h->last==PAM_SUCCESS) h->session=1;
	return h->last;
}
*/
import "C"

import "unsafe"

type pamSession struct{ h *C.wm_pam }

func pamAvailable() bool    { return C.wm_pam_available() != 0 }
func markExternalFDs() bool { return C.wm_fd_cloexec() == 0 }

func startPAM(user, ip, mode string, pass *string) (*pamSession, error) {
	u, a := C.CString(user), C.CString(ip)
	defer C.free(unsafe.Pointer(u))
	defer C.free(unsafe.Pointer(a))
	var cpass *C.char
	password := C.int(0)
	if mode == "pam" {
		if pass == nil {
			return nil, errDenied
		}
		cpass = C.CString(*pass)
		defer C.forget(&cpass)
		password = 1
	} else if mode != "oidc" && mode != "account" {
		return nil, errDenied
	}
	h := C.wm_pam_start(u, a, cpass, password)
	if h == nil {
		return nil, errDenied
	}
	return &pamSession{h: h}, nil
}
func (p *pamSession) username() string { return C.GoString(C.wm_pam_username(p.h)) }
func (p *pamSession) open() error {
	if C.wm_pam_open(p.h) != C.PAM_SUCCESS {
		return errDenied
	}
	return nil
}
func (p *pamSession) close() { C.wm_pam_close(p.h) }
