package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyPersistentMountRequiresExactMountPoint(t *testing.T) {
	dir := t.TempDir()
	mountInfo := filepath.Join(t.TempDir(), "mountinfo")
	line := "36 25 8:1 / " + dir + " rw,relatime - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(mountInfo, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyPersistentMount(dir, mountInfo); err != nil {
		t.Fatalf("expected exact mount point to pass: %v", err)
	}
}

func TestVerifyPersistentMountRejectsOrdinaryDirectory(t *testing.T) {
	dir := t.TempDir()
	mountInfo := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(mountInfo, []byte("36 25 8:1 / /mnt rw - ext4 /dev/sda1 rw\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyPersistentMount(dir, mountInfo); err == nil {
		t.Fatal("expected ordinary directory to be rejected")
	}
}

func TestVerifyPersistentMountUnescapesMountPoint(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "cloud gate")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	mountInfo := filepath.Join(t.TempDir(), "mountinfo")
	line := "36 25 8:1 / " + filepath.Join(parent, "cloud\\040gate") + " rw - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(mountInfo, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyPersistentMount(dir, mountInfo); err != nil {
		t.Fatalf("expected escaped mount point to pass: %v", err)
	}
}

func TestVerifyPersistentMountRejectsSymlink(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	mountInfo := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(mountInfo, []byte(""), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyPersistentMount(link, mountInfo); err == nil {
		t.Fatal("expected symlink to be rejected")
	}
}
