#define pam_start mock_start
#define pam_set_item mock_set_item
#define pam_get_item mock_get_item
#define pam_authenticate mock_authenticate
#define pam_acct_mgmt mock_account
#define pam_setcred mock_cred
#define pam_open_session mock_open
#define pam_close_session mock_close
#define pam_end mock_end
#include "pam_bridge.c"
#include <assert.h>
#include <stdio.h>

struct pam_handle { int marker; };
static struct pam_handle handle;
static const char *expectedUser="fixture_user";
static const char *expectedIP="192.0.2.4";
static char events[32];
static unsigned nevents;
static int fail_auth,fail_acct,fail_session;
static void ev(char c) {assert(nevents<sizeof(events)-1);events[nevents++]=c;events[nevents]=0;}
static void exact(const char *s){assert(strcmp(events,s)==0);nevents=0;events[0]=0;}
int mock_start(const char *service,const char *user,const struct pam_conv *conv,pam_handle_t **h){
	assert(strcmp(service,"webmux")==0 && strcmp(user,expectedUser)==0 && conv->conv!=NULL);*h=&handle;ev('S');return PAM_SUCCESS;}
int mock_set_item(pam_handle_t *h,int type,const void *v){
	assert(h==&handle && type==PAM_RHOST && strcmp(v,expectedIP)==0);ev('R');return PAM_SUCCESS;}
int mock_get_item(const pam_handle_t *h,int type,const void **p){assert(h==&handle && type==PAM_USER);*p=expectedUser;return PAM_SUCCESS;}
int mock_authenticate(pam_handle_t *h,int flags){assert(h==&handle&&(flags&PAM_DISALLOW_NULL_AUTHTOK));ev('A');return fail_auth?PAM_AUTH_ERR:PAM_SUCCESS;}
int mock_account(pam_handle_t *h,int flags){assert(h==&handle&&(flags&PAM_DISALLOW_NULL_AUTHTOK));ev('C');return fail_acct?PAM_ACCT_EXPIRED:PAM_SUCCESS;}
int mock_cred(pam_handle_t *h,int flags){assert(h==&handle);if(flags&PAM_ESTABLISH_CRED){ev('E');return PAM_SUCCESS;}assert(flags&PAM_DELETE_CRED);ev('D');return PAM_SUCCESS;}
int mock_open(pam_handle_t *h,int flags){assert(h==&handle&&flags==0);ev('O');return fail_session?PAM_SESSION_ERR:PAM_SUCCESS;}
int mock_close(pam_handle_t *h,int flags){assert(h==&handle&&(flags&PAM_SILENT));ev('X');return PAM_SUCCESS;}
int mock_end(pam_handle_t *h,int result){(void)result;assert(h==&handle);ev('Z');return PAM_SUCCESS;}

int main(void) {
	wm_pam *s=wm_pam_start(expectedUser,expectedIP,"fixture",1);
	assert(s&&strcmp(wm_pam_username(s),expectedUser)==0&&wm_pam_open(s)==PAM_SUCCESS);wm_pam_close(s);exact("SRACEOXDZ");
	fail_auth=1;
	assert(wm_pam_start(expectedUser,expectedIP,"fixture",1)==NULL);exact("SRAZ");
	s=wm_pam_start(expectedUser,expectedIP,NULL,0);
	assert(s&&wm_pam_open(s)==PAM_SUCCESS);wm_pam_close(s);exact("SRCEOXDZ");
	fail_acct=1;
	assert(wm_pam_start(expectedUser,expectedIP,NULL,0)==NULL);exact("SRCZ");
	fail_auth=0;
	assert(wm_pam_start(expectedUser,expectedIP,"fixture",1)==NULL);exact("SRACZ");
	fail_acct=0;fail_session=1;
	s=wm_pam_start(expectedUser,expectedIP,NULL,0);
	assert(s&&wm_pam_open(s)==PAM_SESSION_ERR);wm_pam_close(s);exact("SRCEODZ");
	(void)&wm_fd_cloexec;
	puts("PASS: mock hook order password, OIDC skips authenticate, failure blocks, credentials/session cleanup correct");
}
