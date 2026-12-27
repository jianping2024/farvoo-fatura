//go:build windows

package main

// openBrowser is a variable so tests never open a real page (see testmain_test.go).
var openBrowser = func(url string) error {
	return shellExecute("open", url, "")
}
