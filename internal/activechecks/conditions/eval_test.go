package conditions

import "testing"

func TestEvaluateEmptyExpression(t *testing.T) {
	result, err := Evaluate("", &EvalContext{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("empty expression should return true")
	}
}

func TestEvaluateHTTPStatusOK(t *testing.T) {
	ctx := &EvalContext{Status: 200, ResponseTime: 100}
	result, err := Evaluate("Status == 200", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("Status == 200 should be true when Status is 200")
	}
}

func TestEvaluateHTTPStatusFail(t *testing.T) {
	ctx := &EvalContext{Status: 500}
	result, err := Evaluate("Status == 200", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result {
		t.Fatal("Status == 200 should be false when Status is 500")
	}
}

func TestEvaluateCompoundExpression(t *testing.T) {
	ctx := &EvalContext{Status: 200, ResponseTime: 450}
	result, err := Evaluate("Status == 200 && ResponseTime < 500", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("compound expression should be true")
	}
}

func TestEvaluateCompoundExpressionFail(t *testing.T) {
	ctx := &EvalContext{Status: 200, ResponseTime: 600}
	result, err := Evaluate("Status == 200 && ResponseTime < 500", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result {
		t.Fatal("compound expression should be false when ResponseTime > 500")
	}
}

func TestEvaluateBodyContains(t *testing.T) {
	ctx := &EvalContext{Body: "server is healthy and running"}
	result, err := Evaluate(`Body contains "healthy"`, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("body contains should be true")
	}
}

func TestEvaluateConnected(t *testing.T) {
	ctx := &EvalContext{Connected: true, ResponseTime: 50}
	result, err := Evaluate("Connected && ResponseTime < 100", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("connected check should be true")
	}
}

func TestEvaluateTLSExpiration(t *testing.T) {
	ctx := &EvalContext{CertificateExpirationHours: 720, Connected: true}
	result, err := Evaluate("CertificateExpirationHours > 168", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("TLS expiration check should be true (720 > 168)")
	}
}

func TestEvaluateDNS(t *testing.T) {
	ctx := &EvalContext{DNSRCode: "NOERROR", DNSAnswer: "1.2.3.4"}
	result, err := Evaluate(`DNSRCode == "NOERROR" && DNSAnswer == "1.2.3.4"`, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("DNS check should be true")
	}
}

func TestEvaluatePingPacketLoss(t *testing.T) {
	ctx := &EvalContext{PacketLoss: 5.0, Latency: 30}
	result, err := Evaluate("PacketLoss <= 10", ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("packet loss check should be true (5 <= 10)")
	}
}

func TestEvaluateJsonpath(t *testing.T) {
	body := `{"data": {"status": "healthy", "version": "1.2.3"}}`
	ctx := &EvalContext{Status: 200, Body: body}
	result, err := Evaluate(`Status == 200 && jsonpath(Body, "data.status") == "healthy"`, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result {
		t.Fatal("jsonpath check should be true")
	}
}

func TestEvaluateJsonpathNotFound(t *testing.T) {
	ctx := &EvalContext{Body: `{"data": {}}`}
	_, err := Evaluate(`jsonpath(Body, "data.missing") == "x"`, ctx)
	if err == nil {
		t.Fatal("expected error for missing jsonpath")
	}
}

func TestEvaluateInvalidSyntax(t *testing.T) {
	_, err := Evaluate("Status === 200", &EvalContext{})
	if err == nil {
		t.Fatal("expected syntax error")
	}
}

func TestValidateValidExpression(t *testing.T) {
	err := Validate(`Status == 200 && ResponseTime < 500`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateInvalidExpression(t *testing.T) {
	err := Validate(`Status ===`)
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateEmptyExpression(t *testing.T) {
	err := Validate("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
