//go:build linux

package launcher

import (
	"strings"
	"testing"
)

func TestRequests(t *testing.T) {
	for _, c := range []struct {
		json string
		ok   bool
	}{
		{`{"v":1,"op":"login","mode":"pam","username":"alice","password":"test","remote_addr":"::1"}`, true},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice@example.test"}`, true},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice@example.test","expected_uid":1600,"expected_gid":1600}`, true},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice@example.test","expected_uid":1600}`, false},
		{`{"v":1,"op":"login","mode":"pam","username":"alice","password":"test","expected_uid":1600,"expected_gid":1600}`, false},
		{`{"v":1,"op":"resume","username":"alice","uid":1001}`, true},
		{`{"v":1,"op":"resume","username":"alice","uid":1001,"generation":"1234567890abcdef1234567890abcdef"}`, false},
		{`{"v":1,"op":"status","username":"alice","uid":1001,"generation":"1234567890abcdef1234567890abcdef"}`, true},
		{`{"v":1,"op":"stop","username":"alice","uid":1001}`, true},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice","uid":0}`, false},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice","password":null}`, false},
		{`{"v":1,"op":"login","mode":"pam","username":"alice","password":"\u0000"}`, false},
		{`{"v":1,"op":"login","mode":"pam","username":"alice","password":"x","remote_addr":"example.test"}`, false},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice","username":"root"}`, false},
		{`{"v":1,"op":"login","mode":"oidc","username":"../../root"}`, false},
		{`{"v":1,"op":"login","mode":"oidc","username":"alice","cmd":"/bin/sh"}`, false},
		{`{"v":1,"op":"status","username":"alice","uid":1001}`, false},
		{`{"v":1,"op":"status","username":"alice","uid":1001,"generation":"0000000000000000000000000000000X"}`, false},
		{`{"v":1,"op":"status","username":"alice","uid":0,"generation":"00000000000000000000000000000000"}`, false},
		{`{"v":1,"op":"status","username":"alice","uid":1001} {}`, false},
	} {
		_, err := readFrame(strings.NewReader(c.json + "\n"))
		if (err == nil) != c.ok {
			t.Errorf("%q got %v want allowed=%v", c.json, err, c.ok)
		}
	}
	if _, err := readFrame(strings.NewReader(strings.Repeat("x", frameMax) + "\n")); err == nil {
		t.Fatal("oversized input accepted")
	}
}
