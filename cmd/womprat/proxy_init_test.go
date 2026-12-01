package main

import (
	"os"
	"strings"
	"testing"
)

func TestWebView2ProxyArgumentsRouteThroughSOCKS(t *testing.T) {
	args := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	for _, want := range []string{
		"--proxy-server=socks5://127.0.0.1:1080",
		"--proxy-bypass-list=127.0.0.1",
		`--host-resolver-rules="MAP * ~NOTFOUND,EXCLUDE 127.0.0.1"`,
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS missing %q in %q", want, args)
		}
	}
	if strings.Contains(args, "socks5h://") {
		t.Fatalf("Chromium/WebView2 proxy args must not use curl socks5h scheme: %q", args)
	}
}

func TestWebView2ProxyArgumentsUseDeterministicDefaultAddress(t *testing.T) {
	if got := getSOCKSAddr(); got != defaultSOCKSAddr {
		t.Fatalf("getSOCKSAddr() = %q, want %q", got, defaultSOCKSAddr)
	}
	if got := webView2BrowserArgs(defaultSOCKSAddr); !strings.Contains(got, "--proxy-server=socks5://"+defaultSOCKSAddr) {
		t.Fatalf("webView2BrowserArgs = %q", got)
	}
}

func TestSetWebView2ProxyArgsUsesBoundAddress(t *testing.T) {
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "before")
	const address = "127.0.0.1:43127"
	if err := setWebView2ProxyArgs(address); err != nil {
		t.Fatalf("setWebView2ProxyArgs: %v", err)
	}
	args := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	if want := "--proxy-server=socks5://" + address; !strings.Contains(args, want) {
		t.Fatalf("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = %q, want %q", args, want)
	}
}
