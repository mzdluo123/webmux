#include "pam_bridge.c"
#include <assert.h>
#include <fcntl.h>
#include <stdio.h>
int main(void) {
	const struct pam_message secret={.msg_style=PAM_PROMPT_ECHO_OFF,.msg="fixture"};
	const struct pam_message visible={.msg_style=PAM_PROMPT_ECHO_ON,.msg="fixture"};
	const struct pam_message info={.msg_style=PAM_TEXT_INFO,.msg="fixture"};
	const struct pam_message *hs[2]={&info,&secret};
	struct pam_response *r=NULL;
	wm_pam h={.secret=strdup("synthetic-placeholder")};
	assert(converse(2,hs,&r,&h)==PAM_SUCCESS && h.used==1);
	assert(r[0].resp==NULL && strcmp(r[1].resp,h.secret)==0);
	forget(&r[1].resp); free(r);r=NULL;
	assert(converse(2,hs,&r,&h)==PAM_CONV_ERR && r==NULL);
	forget(&h.secret);
	assert(converse(2,hs,&r,&h)==PAM_CONV_ERR);
	hs[1]=&visible;assert(converse(2,hs,&r,&h)==PAM_CONV_ERR);
	assert(converse(0,hs,&r,&h)==PAM_CONV_ERR);
	int fds[2]; assert(pipe(fds)==0 && fds[0]>=3 && fds[1]>=3);
	assert(!(fcntl(fds[0],F_GETFD)&FD_CLOEXEC));assert(wm_fd_cloexec()==0);
	assert(fcntl(fds[0],F_GETFD)&FD_CLOEXEC);assert(fcntl(fds[1],F_GETFD)&FD_CLOEXEC);
	(void)&wm_pam_start;(void)&wm_pam_username;(void)&wm_pam_open;
	puts("PASS: one password prompt, no echo/user prompt, repeat/no-password/malformed failed; inherited descriptors marked CLOEXEC");
	return 0;
}
