package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func initCatFileTestRepo(t testing.TB, count int, blobSize int) (string, []string, [][]byte) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")

	oids := make([]string, 0, count)
	contents := make([][]byte, 0, count)
	for i := range count {
		payload := bytes.Repeat([]byte{byte('a' + (i % 26))}, blobSize)
		prefix := fmt.Appendf(nil, "blob-%04d\n", i)
		copy(payload, prefix)
		name := fmt.Sprintf("f-%04d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), payload, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		contents = append(contents, payload)
	}
	run("add", ".")
	run("commit", "-m", "initial")
	for i := range count {
		oid := run("rev-parse", fmt.Sprintf("HEAD:f-%04d.txt", i))
		oids = append(oids, oid)
	}
	return dir, oids, contents
}

func TestCatFilePoolReuseAndCorrectness(t *testing.T) {
	dir, oids, contents := initCatFileTestRepo(t, 20, 4096)
	t.Cleanup(CloseCatFilePool)

	gitPath, commonDir, ok := resolveCatFileKey(dir)
	if !ok {
		t.Fatalf("resolveCatFileKey(%s) = false", dir)
	}
	pool := newCatFilePool(4, 2, 10*time.Second)
	defer pool.close()

	var spawns atomic.Int32
	pool.spawnHook = func(catFileKey) { spawns.Add(1) }

	ctx := context.Background()
	checkKey := catFileKey{gitPath: gitPath, commonDir: commonDir, mode: catFileModeCheck}
	batchKey := catFileKey{gitPath: gitPath, commonDir: commonDir, mode: catFileModeBatch}

	for i, oid := range oids {
		szRaw, err := pool.query(ctx, checkKey, oid, 128)
		if err != nil {
			t.Fatalf("check %d (%s): %v", i, oid, err)
		}
		sz, err := strconv.Atoi(strings.TrimSpace(string(szRaw)))
		if err != nil || sz != len(contents[i]) {
			t.Fatalf("size %d = %q, want %d", i, szRaw, len(contents[i]))
		}
		data, err := pool.query(ctx, batchKey, oid, 1<<20)
		if err != nil {
			t.Fatalf("batch %d (%s): %v", i, oid, err)
		}
		if !bytes.Equal(data, contents[i]) {
			t.Fatalf("blob %d content mismatch", i)
		}
	}

	if got := spawns.Load(); got != 2 {
		t.Fatalf("spawn count = %d, want 2 (1 check + 1 batch)", got)
	}
}

func TestCatFilePoolEdgeCasesAndRepack(t *testing.T) {
	dir, oids, contents := initCatFileTestRepo(t, 4, 2048)
	t.Cleanup(CloseCatFilePool)

	ctx := context.Background()
	// Warm the default pool via ReadGit.
	got, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", oids[0])
	if err != nil || !bytes.Equal(got, contents[0]) {
		t.Fatalf("warm blob read failed: err=%v len=%d", err, len(got))
	}

	// Bare/.git commonDir resolution should work directly too.
	dotGit := filepath.Join(dir, ".git")
	gotBare, err := ReadGit(ctx, dotGit, 1<<20, "cat-file", "blob", oids[1])
	if err != nil || !bytes.Equal(gotBare, contents[1]) {
		t.Fatalf("gitdir blob read failed: err=%v", err)
	}

	// Size limit exceeded must return ErrTooLarge without poisoning subsequent reads.
	if _, err := ReadGit(ctx, dir, 100, "cat-file", "blob", oids[0]); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized blob err = %v, want ErrTooLarge", err)
	}

	// Non-blob (commit) OID must fail cleanly for `cat-file blob` but succeed for `-s`.
	headOIDRaw, err := ReadGit(ctx, dir, 128, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v", err)
	}
	headOID := strings.TrimSpace(string(headOIDRaw))
	if _, err := ReadGit(ctx, dir, 128, "cat-file", "-s", headOID); err != nil {
		t.Fatalf("cat-file -s commit failed: %v", err)
	}
	if _, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", headOID); err == nil {
		t.Fatalf("cat-file blob on commit succeeded, want error")
	}

	// Missing OID fails cleanly and leaves pool usable.
	missingOID := strings.Repeat("0", len(oids[0]))
	if _, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", missingOID); err == nil {
		t.Fatalf("missing OID succeeded, want error")
	}

	// Create a new object and repack with `git gc` after workers are already running.
	newPayload := []byte("created-after-pool-started\n")
	if err := os.WriteFile(filepath.Join(dir, "after.txt"), newPayload, 0o600); err != nil {
		t.Fatalf("write after.txt: %v", err)
	}
	for _, args := range [][]string{
		{"-C", dir, "add", "after.txt"},
		{"-C", dir, "commit", "-m", "second"},
		{"-C", dir, "gc", "--aggressive", "--prune=now"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	newOIDOut, err := ReadGit(ctx, dir, 128, "rev-parse", "HEAD:after.txt")
	if err != nil {
		t.Fatalf("rev-parse new blob: %v", err)
	}
	newOID := strings.TrimSpace(string(newOIDOut))
	gotNew, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", newOID)
	if err != nil || !bytes.Equal(gotNew, newPayload) {
		t.Fatalf("read after gc failed: err=%v got=%q", err, gotNew)
	}
}

func TestCatFilePoolIdleReapAndLRUEviction(t *testing.T) {
	dirA, oidsA, _ := initCatFileTestRepo(t, 1, 64)
	dirB, oidsB, _ := initCatFileTestRepo(t, 1, 64)
	dirC, oidsC, _ := initCatFileTestRepo(t, 1, 64)

	gitA, commonA, okA := resolveCatFileKey(dirA)
	gitB, commonB, okB := resolveCatFileKey(dirB)
	gitC, commonC, okC := resolveCatFileKey(dirC)
	if !okA || !okB || !okC {
		t.Fatal("failed to resolve repo keys")
	}

	// Use a generous idle TTL for LRU eviction so slow subprocess startup under
	// -race cannot trigger idle reaping before the hard-cap assertion runs.
	lruPool := newCatFilePool(2, 1, 10*time.Second)
	defer lruPool.close()

	ctx := context.Background()
	for _, tc := range []struct {
		key catFileKey
		oid string
	}{
		{catFileKey{gitPath: gitA, commonDir: commonA, mode: catFileModeCheck}, oidsA[0]},
		{catFileKey{gitPath: gitB, commonDir: commonB, mode: catFileModeCheck}, oidsB[0]},
		{catFileKey{gitPath: gitC, commonDir: commonC, mode: catFileModeCheck}, oidsC[0]},
	} {
		if _, err := lruPool.query(ctx, tc.key, tc.oid, 128); err != nil {
			t.Fatalf("query %s: %v", tc.oid, err)
		}
		time.Sleep(5 * time.Millisecond)
	}

	lruPool.mu.Lock()
	total := lruPool.totalWorkers
	_, hasA := lruPool.idle[catFileKey{gitPath: gitA, commonDir: commonA, mode: catFileModeCheck}]
	lruPool.mu.Unlock()
	if total != 2 {
		t.Fatalf("totalWorkers = %d, want 2 (hard cap)", total)
	}
	if hasA {
		t.Fatalf("oldest repo A was not evicted by LRU")
	}

	// Verify the idle TTL reaper reclaims idle workers independently.
	reapPool := newCatFilePool(2, 1, 60*time.Millisecond)
	defer reapPool.close()
	if _, err := reapPool.query(ctx, catFileKey{gitPath: gitA, commonDir: commonA, mode: catFileModeCheck}, oidsA[0], 128); err != nil {
		t.Fatalf("reap query %s: %v", oidsA[0], err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		reapPool.mu.Lock()
		n := reapPool.totalWorkers
		reapPool.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	reapPool.mu.Lock()
	left := reapPool.totalWorkers
	reapPool.mu.Unlock()
	t.Fatalf("idle workers not reaped after TTL: totalWorkers=%d", left)
}

func TestCatFilePoolConcurrencyAndCancellation(t *testing.T) {
	dir, oids, contents := initCatFileTestRepo(t, 12, 1024)
	t.Cleanup(CloseCatFilePool)

	// Cancelled context returns ErrTimeout immediately.
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadGit(cancelledCtx, dir, 1<<20, "cat-file", "blob", oids[0]); !errors.Is(err, ErrTimeout) {
		t.Fatalf("cancelled ReadGit err = %v, want ErrTimeout", err)
	}

	// Concurrent reads across multiple goroutines under -race.
	var wg sync.WaitGroup
	errCh := make(chan error, 48)
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 6 {
				idx := (worker + i) % len(oids)
				data, err := ReadGit(context.Background(), dir, 1<<20, "cat-file", "blob", oids[idx])
				if err != nil {
					errCh <- fmt.Errorf("blob %d: %w", idx, err)
					return
				}
				if !bytes.Equal(data, contents[idx]) {
					errCh <- fmt.Errorf("blob %d content mismatch", idx)
					return
				}
				szOut, err := ReadGit(context.Background(), dir, 128, "cat-file", "-s", oids[idx])
				if err != nil {
					errCh <- fmt.Errorf("size %d: %w", idx, err)
					return
				}
				if strings.TrimSpace(string(szOut)) != strconv.Itoa(len(contents[idx])) {
					errCh <- fmt.Errorf("size %d mismatch: %q", idx, szOut)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func TestWindowsCatFilePoolLifecycle(t *testing.T) {
	dir, oids, contents := initCatFileTestRepo(t, 3, 512)
	ctx := context.Background()
	for i, oid := range oids {
		data, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", oid)
		if err != nil {
			t.Fatalf("blob %d: %v", i, err)
		}
		if !bytes.Equal(data, contents[i]) {
			t.Fatalf("blob %d mismatch", i)
		}
	}
	// Draining releases all pooled git processes so TempDir cleanup succeeds on Windows.
	CloseCatFilePool()
	defaultCatFilePool.mu.Lock()
	remaining := defaultCatFilePool.totalWorkers
	defaultCatFilePool.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("remaining workers after CloseCatFilePool = %d, want 0", remaining)
	}
}

func BenchmarkCatFile100Blobs(b *testing.B) {
	dir, oids, _ := initCatFileTestRepo(b, 100, 4096)
	b.Cleanup(CloseCatFilePool)
	ctx := context.Background()

	b.Run("pooled", func(b *testing.B) {
		// Warm worker once before timing steady-state reads.
		if _, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", oids[0]); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		for range b.N {
			for _, oid := range oids {
				if _, err := ReadGit(ctx, dir, 128, "cat-file", "-s", oid); err != nil {
					b.Fatal(err)
				}
				if _, err := ReadGit(ctx, dir, 1<<20, "cat-file", "blob", oid); err != nil {
					b.Fatal(err)
				}
			}
		}
	})

	b.Run("oneshot", func(b *testing.B) {
		b.ResetTimer()
		for range b.N {
			for _, oid := range oids {
				if _, err := readGitCommand(ctx, dir, 128, nil, nil, "cat-file", "-s", oid); err != nil {
					b.Fatal(err)
				}
				if _, err := readGitCommand(ctx, dir, 1<<20, nil, nil, "cat-file", "blob", oid); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
