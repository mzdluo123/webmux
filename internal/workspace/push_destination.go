package workspace

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// pushDestination is where a push to a remote goes.
type pushDestination struct {
	url string // raw: can hold credentials, never shown or logged
	// submodules is the --recurse-submodules mode: pushing submodules along
	// is never part of what was confirmed.
	submodules string
	blockers   []Issue
	warnings   []Issue
}

// remoteHelperURL matches "<helper>::<address>".
var remoteHelperURL = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+.-]*::`)

// leaseTransports are the URL schemes whose server compares the old commit
// itself while it updates the ref.
var leaseTransports = []string{"file", "git", "ssh", "git+ssh", "ssh+git", "http", "https"}

// readPushDestination resolves where Git would push for remote and blocks what
// would reach further than one branch of one repository.
func (s *Service) readPushDestination(ctx context.Context, anchor, remote string) (pushDestination, error) {
	dest := pushDestination{submodules: "no", blockers: []Issue{}, warnings: []Issue{}}
	block := func(code, message string) {
		dest.blockers = append(dest.blockers, Issue{Code: code, Message: message})
	}
	if !plainRevision(remote) {
		block(issueRemote, "远程名称无法安全使用，请在终端操作")
		return dest, nil
	}
	pushURLs, err := s.remoteURLs(ctx, anchor, remote, "--push")
	if err != nil {
		return dest, err
	}
	switch len(pushURLs) {
	case 0:
		block(issueRemote, "远程 "+remote+" 不存在或没有推送地址")
		return dest, nil
	case 1:
		dest.url = pushURLs[0]
	default:
		block("multiple_push_urls", fmt.Sprintf("远程 %s 配置了 %d 个推送地址，Git 会逐个更新且无法一起成功或失败；请只保留一个推送地址后重试", remote, len(pushURLs)))
		return dest, nil
	}

	mirror, err := s.configBool(ctx, anchor, "remote."+remote+".mirror")
	if err != nil {
		return dest, err
	}
	if mirror {
		block("mirror", "远程 "+remote+" 配置为镜像 (mirror)，推送会覆盖全部引用，不能只更新一个分支")
	}
	helper, _, err := s.configValue(ctx, anchor, "remote."+remote+".vcs")
	if err != nil {
		return dest, err
	}
	scheme, _, hasScheme := strings.Cut(dest.url, "://")
	if helper != "" || remoteHelperURL.MatchString(dest.url) || hasScheme && !slices.Contains(leaseTransports, strings.ToLower(scheme)) {
		block("transport", "远程 "+remote+" 使用自定义传输程序，无法保证按预期提交更新，请在终端操作")
	}

	for _, key := range []string{"push.recurseSubmodules", "submodule.recurse"} {
		value, set, err := s.configValue(ctx, anchor, key)
		if err != nil {
			return dest, err
		}
		if set {
			if !slices.Contains([]string{"no", "false", "off", "0"}, strings.ToLower(value)) {
				dest.submodules = "check"
			}
			break
		}
	}
	if option, _, err := s.configValue(ctx, anchor, "push.pushOption"); err != nil {
		return dest, err
	} else if option != "" {
		dest.warnings = append(dest.warnings, Issue{Code: "push_options", Message: "已配置的推送选项 (push.pushOption) 不会随这次操作发送"})
	}
	fetchURLs, err := s.remoteURLs(ctx, anchor, remote)
	if err != nil {
		return dest, err
	}
	if len(fetchURLs) == 0 || fetchURLs[0] != dest.url {
		dest.warnings = append(dest.warnings, Issue{Code: "push_url_differs", Message: "推送地址与获取地址不同；下方状态来自获取地址，两处分支不一致时 Git 会拒绝更新"})
	}
	return dest, nil
}

// remoteURLs lists what Git really uses, insteadOf and pushInsteadOf applied;
// none for a remote that does not exist.
func (s *Service) remoteURLs(ctx context.Context, anchor, remote string, options ...string) ([]string, error) {
	args := append([]string{"remote", "get-url", "--all"}, options...)
	data, err := s.git(ctx, anchor, append(args, "--end-of-options", remote)...)
	if err != nil {
		if errorKind(err) == ErrInternal {
			return nil, nil
		}
		return nil, err
	}
	urls := strings.Split(outputLine(data), "\n")
	return slices.DeleteFunc(urls, func(url string) bool { return url == "" }), nil
}

func (s *Service) configBool(ctx context.Context, cwd, key string) (bool, error) {
	value, set, err := s.configValue(ctx, cwd, key)
	if err != nil || !set {
		return false, err
	}
	// A key without a value reads as "" and means true.
	return !slices.Contains([]string{"false", "no", "off", "0"}, strings.ToLower(value)), nil
}

// protectedNames are blocked from deletion and never quick to replace, also
// when the remote's default branch is another one or unknown.
var protectedNames = []string{"main", "master", "trunk", "develop", "production"}

// Why a remote branch is protected.
const (
	ProtectedDefault = "default"
	ProtectedByName  = "name"
)

// remoteProtection tells whether trackingRef mirrors a protected branch; known
// is false when the clone does not record the remote's default branch. Server
// side protection rules are not visible to Git.
func (s *Service) remoteProtection(ctx context.Context, anchor, remote, target, trackingRef string) (protection string, known bool, err error) {
	stdout, run := s.runGit(ctx, anchor, nil, "symbolic-ref", "--quiet", "refs/remotes/"+remote+"/HEAD")
	known, err = gitAnswer(run, "symbolic-ref")
	if err != nil {
		return "", false, err
	}
	head := outputLine(stdout.Bytes())
	switch {
	case known && head == trackingRef:
		return ProtectedDefault, known, nil
	case slices.Contains(protectedNames, strings.ToLower(target)):
		return ProtectedByName, known, nil
	}
	return "", known, nil
}

func defaultUnknownWarning(remote string) Issue {
	return Issue{Code: "default_unknown", Message: "本地没有记录 " + remote + " 的默认分支，请自行确认它不是默认分支；可用 git remote set-head " + shellQuoteArg(remote) + " --auto 更新"}
}
