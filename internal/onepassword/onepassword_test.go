package onepassword

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func stubOp(t *testing.T, lookErr error, stdout, stderr string, runErr error) *[]string {
	t.Helper()
	origLook, origRun := lookPath, runOp
	t.Cleanup(func() { lookPath, runOp = origLook, origRun })
	var gotArgs []string
	lookPath = func(file string) (string, error) {
		if lookErr != nil {
			return "", lookErr
		}
		return "/usr/bin/" + file, nil
	}
	runOp = func(ctx context.Context, path string, args ...string) ([]byte, []byte, error) {
		gotArgs = args
		return []byte(stdout), []byte(stderr), runErr
	}
	return &gotArgs
}

func Test_Read(t *testing.T) {
	ref := "op://vault/item/private key"
	args := stubOp(t, nil, "KEYDATA", "", nil)
	got, err := Read(context.Background(), ref)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != "KEYDATA" {
		t.Errorf("got %q", got)
	}
	if want := []string{"read", "--no-newline", ref}; !reflect.DeepEqual(*args, want) {
		t.Errorf("args = %v, want %v", *args, want)
	}
}

func Test_Read_NotInstalled(t *testing.T) {
	stubOp(t, errors.New("not found"), "", "", nil)
	_, err := Read(context.Background(), "op://v/i/f")
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("got %v", err)
	}
}

func Test_Read_Failed(t *testing.T) {
	stubOp(t, nil, "SECRET", " item not found \n", errors.New("exit status 1"))
	_, err := Read(context.Background(), "op://v/i/f")
	if err == nil || !strings.Contains(err.Error(), "failed to read op://v/i/f: item not found") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Error("error must not include stdout")
	}

	// empty stderr falls back to the exec error
	stubOp(t, nil, "", "", errors.New("exit status 1"))
	_, err = Read(context.Background(), "op://v/i/f")
	if err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("got %v", err)
	}
}

func Test_Read_Empty(t *testing.T) {
	stubOp(t, nil, "", "", nil)
	_, err := Read(context.Background(), "op://v/i/f")
	if err == nil || !strings.Contains(err.Error(), "no value") {
		t.Errorf("got %v", err)
	}
}
