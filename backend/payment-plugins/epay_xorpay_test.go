package paymentplugins

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type xorPayTransport func(*http.Request) (*http.Response, error)

func (rt xorPayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func xorPayClient(handle func(*http.Request) string) *EpayProvider {
	return NewEpayProvider(&http.Client{Transport: xorPayTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(handle(r)))}, nil
	})})
}

func TestXorPayCheckout(t *testing.T) {
	config := Config{"pid": "12345", "key": "test-key", "gateway": "https://xorpay.com/yipay/", "payTypes": "alipay,wxpay", "checkoutMode": "qr_code"}
	request := CreateRequest{MerchantOrderNo: "order-1", Description: "充值", AmountFen: 100, Currency: "CNY", NotifyURL: "https://merchant.example/callback", ReturnURL: "https://merchant.example/return"}
	for _, method := range []string{"alipay", "wxpay"} {
		request.Method = method
		p := xorPayClient(func(r *http.Request) string {
			if r.Method != "POST" || r.URL.String() != "https://xorpay.com/yipay/mapi" {
				t.Fatal("incorrect XorPay API endpoint")
			}
			form := mustEpayForm(t, r)
			if form["type"] != method || form["money"] != "1.00" || form["clientip"] == "" || form["sign"] != epayMD5Sign(form, config["key"]) || form["key"] != "" {
				t.Fatal("incorrect signed checkout")
			}
			return `{"code":1,"qrcode":"https://pay.example/qr"}`
		})
		c, err := p.CreateOrder(context.Background(), config, request)
		if err != nil || c.Mode != "qr_code" || c.Value != "https://pay.example/qr" {
			t.Fatalf("checkout: %v, %v", c, err)
		}
	}
	config["submitMode"] = "submit"
	config["checkoutMode"] = "redirect"
	c, err := NewEpayProvider(nil).CreateOrder(context.Background(), config, request)
	u, parse := url.Parse(c.Value)
	if err != nil || parse != nil || u.Path != "/yipay/submit" || u.Host != "xorpay.com" || u.Query().Get("sign") == "" || strings.Contains(c.Value, config["key"]) {
		t.Fatal("invalid XorPay redirect")
	}
	for _, gateway := range []string{"http://xorpay.com/yipay", "https://xorpay.com/yipay/mapi.php", "https://xorpay.com/"} {
		config["gateway"] = gateway
		if NewEpayProvider(nil).ValidateConfig(config) == nil {
			t.Fatal("invalid gateway accepted", gateway)
		}
	}
}

func TestXorPaySignedStatus(t *testing.T) {
	config := Config{"pid": "12345", "key": "test-key", "gateway": "https://xorpay.com/yipay"}
	const orderNo = "order+1"
	for _, tc := range []struct {
		body                      string
		missing, expired, waiting bool
	}{
		{`{"status":"not_exist"}`, true, false, false},
		{`{"status":"expire"}`, false, true, false},
		{`{"status":"new"}`, false, false, true},
		{`{"status":"payed"}`, false, false, false},
		{`{"status":"success"}`, false, false, false},
		{`{"status":"fee_error"}`, false, false, false},
		{`{"status":"new","order_id":"other"}`, false, false, false},
		{`{"status":"expire","aid":"other"}`, false, false, false},
		{`{"status":"unknown"}`, false, false, false},
		{`{}`, false, false, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			p := xorPayClient(func(r *http.Request) string {
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "xorpay.com" || r.URL.Path != "/api/query2/12345" || q.Get("order_id") != orderNo || q.Get("sign") != epayMD5Hex(orderNo+"test-key") || len(q) != 2 || strings.Contains(r.URL.String(), "test-key") {
					t.Fatal("unsafe query")
				}
				return tc.body
			})
			result, err := p.QueryOrder(context.Background(), config, QueryRequest{MerchantOrderNo: orderNo})
			if (err == nil) != (tc.expired || tc.waiting) || errors.Is(err, ErrOrderNotFound) != tc.missing || result.Closed != tc.expired || result.Paid || err == nil && result.MerchantOrderNo != orderNo {
				t.Errorf("query: %+v %v", result, err)
			}
			closed, err := p.CloseOrder(context.Background(), config, CloseRequest{MerchantOrderNo: orderNo})
			wantClose := tc.expired || tc.waiting
			if (err == nil) != wantClose || errors.Is(err, ErrOrderNotFound) != tc.missing || closed.Closed != wantClose || closed.Paid {
				t.Errorf("close: %+v %v", closed, err)
			}
			if tc.waiting && (closed.ProviderStatus != "LOCAL_CLOSED" || closed.MerchantOrderNo != orderNo) || tc.expired && closed.ProviderStatus != "expire" {
				t.Errorf("unexpected close status: %+v", closed)
			}
		})
	}
}
