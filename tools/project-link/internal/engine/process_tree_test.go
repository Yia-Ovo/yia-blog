package engine

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestManagedTreeHelper(t *testing.T) {
	mode := os.Getenv("YIA_TREE_HELPER")
	if mode == "" {
		return
	}
	path := os.Getenv("YIA_TREE_HEARTBEAT")
	if mode == "child" {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(2)
		}
		defer file.Close()
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			_, _ = file.Write([]byte("x"))
			_ = file.Sync()
			time.Sleep(20 * time.Millisecond)
		}
		os.Exit(0)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestManagedTreeHelper$")
	child.Env = append(os.Environ(), "YIA_TREE_HELPER=child")
	child.Stdout = io.Discard
	child.Stderr = io.Discard
	if err := child.Start(); err != nil {
		os.Exit(2)
	}
	fmt.Println("ready")
	time.Sleep(5 * time.Second)
	os.Exit(0)
}

func TestManagedTreeStopsToolChildren(t *testing.T) {
	path := t.TempDir() + string(os.PathSeparator) + "heartbeat"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestManagedTreeHelper$")
	cmd.Env = append(os.Environ(), "YIA_TREE_HELPER=parent", "YIA_TREE_HEARTBEAT="+path)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := startProcessTree(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ready := make(chan bool, 1)
	go func() { s := bufio.NewScanner(stdout); ready <- s.Scan() }()
	select {
	case ok := <-ready:
		if !ok {
			t.Fatal("helper failed")
		}
	case <-time.After(time.Second):
		t.Fatal("helper timeout")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st, e := os.Stat(path); e == nil && st.Size() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("parent was not stopped")
	}
	if err := tree.terminate(time.Second); err != nil {
		t.Fatal(err)
	}
	a, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != len(b) {
		t.Fatal("tool child continued writing after stop confirmation")
	}
}
