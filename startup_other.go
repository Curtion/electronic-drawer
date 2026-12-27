//go:build !windows || !mygo_updates

package main

func allowStartup() bool { return true }
