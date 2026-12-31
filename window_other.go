//go:build !windows

package main

import "log"

func fatal(text string)           { log.Fatal(text) }
func focusExisting()              {}
func openFolder(p string) error   { return nil }
func openWindow(url, data string) { log.Println("open", url); select {} }
