package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// givenCopy writes a credentials file elsewhere that holds password as the
// archive password of the instance folder folder.
func givenCopy(t *testing.T, path, folder, password string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("version: 1\ninstances:\n  "+folder+":\n    archive_password: "+password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A credentials file given again at the same path is read again: a copy
// replaced there is what counts, not the first one read.
func TestAddCredentialsFileRereadsTheSamePath(t *testing.T) {
	coretest.CoreTestFixture(t)
	t.Cleanup(ResetKeyringForTest)
	copyOf := filepath.Join(t.TempDir(), "copy.credentials")
	givenCopy(t, copyOf, "chem-11111111", "old")
	if _, err := AddCredentialsFile(copyOf); err != nil {
		t.Fatal(err)
	}
	givenCopy(t, copyOf, "chem-11111111", "new")
	if _, err := AddCredentialsFile(copyOf); err != nil {
		t.Fatal(err)
	}
	if got := GivenCredentialsOf("chem-11111111").ArchivePassword; got != "new" {
		t.Errorf("the copy given again was served from the first read: %q", got)
	}
	if n := len(givenCredentialsList()); n != 1 {
		t.Errorf("the same file is listed %d times", n)
	}
}

// What a request gives (credentials files, key files) is forgotten when it
// ends, and not when a request inside it does.
func TestGivenForRequestForgetsWhatItGave(t *testing.T) {
	coretest.CoreTestFixture(t)
	t.Cleanup(ResetKeyringForTest)
	_, keyContent, err := newIdentity(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(keyFile, keyContent, 0o600); err != nil {
		t.Fatal(err)
	}
	copyOf := filepath.Join(t.TempDir(), "copy.credentials")
	givenCopy(t, copyOf, "chem-11111111", "pw")

	outer := GivenForRequest()
	ids, err := AddKeyFile(keyFile)
	if err != nil || len(ids) != 1 {
		t.Fatalf("AddKeyFile: %v, %v", ids, err)
	}
	if _, err := AddCredentialsFile(copyOf); err != nil {
		t.Fatal(err)
	}
	GivenForRequest()() // another request, begun and ended
	if !HaveKey(ids[0]) || GivenCredentialsOf("chem-11111111").Empty() {
		t.Fatal("a request that ended forgot what an open one gave")
	}
	outer()
	if HaveKey(ids[0]) || !GivenCredentialsOf("chem-11111111").Empty() {
		t.Error("what the request gave outlived it")
	}
}

// Two requests at the same time don't see what the other was given; a
// goroutine a request starts with core.Go does.
func TestGivenForRequestIsForThatRequestOnly(t *testing.T) {
	coretest.CoreTestFixture(t)
	t.Cleanup(ResetKeyringForTest)
	_, keyContent, err := newIdentity(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(keyFile, keyContent, 0o600); err != nil {
		t.Fatal(err)
	}
	copyOf := filepath.Join(t.TempDir(), "copy.credentials")
	givenCopy(t, copyOf, "chem-11111111", "pw")

	end := GivenForRequest()
	defer end()
	ids, err := AddKeyFile(keyFile)
	if err != nil || len(ids) != 1 {
		t.Fatalf("AddKeyFile: %v, %v", ids, err)
	}
	if _, err := AddCredentialsFile(copyOf); err != nil {
		t.Fatal(err)
	}
	sees := func() bool { return HaveKey(ids[0]) || !GivenCredentialsOf("chem-11111111").Empty() }

	other := make(chan bool)
	go func() {
		defer GivenForRequest()()
		other <- sees()
	}()
	if <-other {
		t.Error("another request sees what this one was given")
	}
	own := make(chan bool)
	core.Go(func() { own <- HaveKey(ids[0]) && !GivenCredentialsOf("chem-11111111").Empty() })
	if !<-own {
		t.Error("a goroutine of the request doesn't find what it was given")
	}
}
