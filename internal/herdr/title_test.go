package herdr

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestProjectTitles(t *testing.T) {
	const untouched = "\x1b]8;;file:///workspace\x1b\\link\x1b]8;;\x1b\\" +
		"\x1b]7501;state=working:app=pi\x1b\\\x1b[1m/workspace\x1b[0m\n" +
		"\x1bPqdata\x1b]2;workspace\a\x1b\\" + // Embedded in DCS, not a title.
		"\x1b]2;workspace\x18" // Cancelled title.
	const input = "\x1b]0;π - Fix issue - workspace\a\x1b]2;/workspace/subdir\x1b\\" +
		"\x1b]2;Claude session\a\x1b]2;[nook] café repo - already marked\a" + untouched + "\x1b]2;/workspace"
	const want = "\x1b]0;[nook] café repo - Fix issue\a\x1b]2;[nook] café repo/subdir\x1b\\" +
		"\x1b]2;[nook] café repo - Claude session\a\x1b]2;[nook] café repo - already marked\a" + untouched + "\x1b]2;/workspace"
	for size := 1; size <= len(input); size++ {
		var out bytes.Buffer
		w := ProjectTitles(&out, "/parent/café repo")
		for pos := 0; pos < len(input); pos += size {
			chunk := []byte(input[pos:min(pos+size, len(input))])
			if n, err := w.Write(chunk); n != len(chunk) || err != nil {
				t.Fatalf("chunk size %d: wrote %d of %d: %v", size, n, len(chunk), err)
			}
		}
		if err := w.Flush(); err != nil || out.String() != want {
			t.Fatalf("chunk size %d: got %q, want %q, flush err: %v", size, out.String(), want, err)
		}
	}
}

func TestInitialProjectTitle(t *testing.T) {
	var out bytes.Buffer
	w := ProjectTitles(&out, "/parent/workspace")
	if err := w.SetInitialTitle(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "\x1b]2;[nook] workspace\x1b\\"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestProjectTitlesPassThroughOversizedSequence(t *testing.T) {
	var out bytes.Buffer
	w := ProjectTitles(&out, "/parent/repo")
	oversized := "\x1b]2;" + strings.Repeat("x", maxTitleBytes) + " - workspace\a"
	if _, err := w.Write([]byte(oversized + "\x1b]2;workspace\a")); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), oversized+"\x1b]2;[nook] repo\a"; got != want {
		t.Fatal("oversized title changed or next title not translated")
	}
}

func TestProjectTitlesWaitForNonblockingStdout(t *testing.T) {
	var fds [2]int
	if err := unix.Pipe(fds[:]); err != nil {
		t.Fatal(err)
	}
	r, f := os.NewFile(uintptr(fds[0]), "reader"), os.NewFile(uintptr(fds[1]), "stdout")
	defer r.Close()
	defer f.Close()
	// Like inherited stdout, f was opened as blocking before the child
	// changed its flags. os.File has no runtime poller for this descriptor.
	if err := unix.SetNonblock(fds[1], true); err != nil {
		t.Fatal(err)
	}
	fill := bytes.Repeat([]byte{'x'}, 4096)
	for _, chunk := range [][]byte{fill, fill[:1]} {
		for {
			if _, err := f.Write(chunk); errors.Is(err, unix.EAGAIN) {
				break
			} else if err != nil {
				t.Fatal(err)
			}
		}
	}
	w := ProjectTitles(f, "/parent/repo")
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(w, "\x1b]2;workspace\a")
		written <- err
	}()
	select {
	case err := <-written:
		t.Fatalf("write returned while stdout was full: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	drained := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(r)
		drained <- data
	}()
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("write did not resume after draining stdout")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(<-drained, []byte("\x1b]2;[nook] repo\a")) {
		t.Fatal("translated title did not reach stdout")
	}
}

func TestProjectTitlesSkipUnsafeFolderNames(t *testing.T) {
	for _, path := range []string{"/parent/name\x1b", "/parent/name\u009d", "/parent/name\xff"} {
		if projectTitle(path) != "" || ProjectTitles(&bytes.Buffer{}, path) != nil {
			t.Errorf("wrapped output for %q", path)
		}
	}
}
