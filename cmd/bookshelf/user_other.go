//go:build !linux

package main

// These only matter in a Docker container, which runs Linux.

func dropPrivileges(string) error { return nil }

func matchOwner(string, string) error { return nil }
