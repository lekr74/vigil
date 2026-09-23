package conditions

import (
	"fmt"

	"github.com/expr-lang/expr"
	"github.com/tidwall/gjson"
)

// EvalContext contains variables available for condition evaluation.
type EvalContext struct {
	AutodiscoverValid          bool    `expr:"AutodiscoverValid"`
	Status                     int     `expr:"Status"`
	ResponseTime               int     `expr:"ResponseTime"`
	Body                       string  `expr:"Body"`
	Connected                  bool    `expr:"Connected"`
	CertificateExpirationHours float64 `expr:"CertificateExpirationHours"`
	CertificateIssuer          string  `expr:"CertificateIssuer"`
	PacketLoss                 float64 `expr:"PacketLoss"`
	Latency                    int     `expr:"Latency"`
	DNSRCode                   string  `expr:"DNSRCode"`
	DNSAnswer                  string  `expr:"DNSAnswer"`
}

func customFuncOptions() []expr.Option {
	return []expr.Option{
		expr.Function("jsonpath", func(params ...any) (any, error) {
			body, ok := params[0].(string)
			if !ok {
				return nil, fmt.Errorf("jsonpath: first argument must be a string")
			}
			path, ok := params[1].(string)
			if !ok {
				return nil, fmt.Errorf("jsonpath: second argument must be a string")
			}
			result := gjson.Get(body, path)
			if !result.Exists() {
				return nil, fmt.Errorf("jsonpath %q not found", path)
			}
			return result.Value(), nil
		},
			new(func(string, string) any),
		),
	}
}

const maxExpressionLength = 2000

// Evaluate evaluates a condition expression against an EvalContext.
func Evaluate(expression string, ctx *EvalContext) (bool, error) {
	if expression == "" {
		return true, nil
	}
	if len(expression) > maxExpressionLength {
		return false, fmt.Errorf("expression too long: %d chars (max %d)", len(expression), maxExpressionLength)
	}

	opts := []expr.Option{
		expr.Env(ctx),
		expr.AsBool(),
	}
	opts = append(opts, customFuncOptions()...)

	program, err := expr.Compile(expression, opts...)
	if err != nil {
		return false, fmt.Errorf("condition syntax error: %w", err)
	}

	output, err := expr.Run(program, ctx)
	if err != nil {
		return false, fmt.Errorf("condition eval error: %w", err)
	}

	return output.(bool), nil
}

// Validate checks that an expression is syntactically correct without executing it.
func Validate(expression string) error {
	if expression == "" {
		return nil
	}
	if len(expression) > maxExpressionLength {
		return fmt.Errorf("expression too long: %d chars (max %d)", len(expression), maxExpressionLength)
	}
	opts := []expr.Option{
		expr.Env(&EvalContext{}),
		expr.AsBool(),
	}
	opts = append(opts, customFuncOptions()...)
	_, err := expr.Compile(expression, opts...)
	return err
}
