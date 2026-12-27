package main

import (
	"os"
	"sync/atomic"
	"testing"
)

// lastOpenedURL is the page the code under test last asked the browser to open.
var lastOpenedURL atomic.Value

func TestMain(m *testing.M) {
	openBrowser = func(url string) error {
		lastOpenedURL.Store(url)
		return nil
	}
	os.Exit(m.Run())
}
