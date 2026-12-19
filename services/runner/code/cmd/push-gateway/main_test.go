package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppleHeadersAndInvalidation(t *testing.T) {
	service := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apns-expiration") != "123456" || r.URL.Path != "/3/device/abcd" || r.Header.Get("apns-topic") != "test" || r.Header.Get("apns-priority") != "10" || r.Header.Get("apns-collapse-id") != "opaque" || r.Header.Get("apns-push-type") != "alert" {
			t.Error("wrong APNs request")
		}
		w.WriteHeader(400)
		w.Write([]byte(`{"reason":"BadDeviceToken"}`))
	}))
	defer service.Close()
	a := apple{service.URL, "test", service.Client()}
	if a.send(t.Context(), "abcd", nil, "opaque", "high", 123456) != 410 {
		t.Fatal("invalid token retained")
	}
}
