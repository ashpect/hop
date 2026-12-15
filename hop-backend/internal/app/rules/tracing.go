package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/compose"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Tracing (12-rule-flow.md, "Tracing"): Eino's hooks of one turn become
// OpenTelemetry spans with the OpenInference fields, sent to a Phoenix that
// Hop hosts itself, and each step is also one line in the log. One trace per
// owner message or click: the graph, its nodes, and the model calls and tool
// runs that the llm node reports itself (graph.go). Every span carries the
// conversation id as session.id, which ties a conversation's traces together.

// tracer is nil while tracing is off. StartTracing sets it, and so do tests.
var tracer trace.Tracer

// modelRun names a model call for the hooks: the span "claude".
var modelRun = &callbacks.RunInfo{Name: "claude", Type: "anthropic", Component: components.ComponentOfChatModel}

// stepKey holds a step in ctx from its start hook to its end hook, so an end
// hook closes its own step, never its parent's.
type stepKey struct{}

type stepStart struct {
	began time.Time
	span  trace.Span // nil while tracing is off
}

// StartTracing turns tracing on when endpoint is Phoenix's full OTLP address,
// such as http://127.0.0.1:6006/v1/traces. Empty, or not such an address,
// leaves it off, and the flow runs the same. stop sends the spans still
// queued and returns by its ctx's deadline.
func StartTracing(endpoint string) (stop func(context.Context) error) {
	stop = func(context.Context) error { return nil }
	if endpoint == "" {
		return stop
	}
	// Checked here: the exporter sends a bad address quietly to localhost:4318,
	// and without the path Phoenix refuses every span.
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || !strings.HasSuffix(u.Path, "/v1/traces") {
		slog.Warn("tracing off: OTEL_EXPORTER_OTLP_TRACES_ENDPOINT must be a full http or https address ending in /v1/traces, such as http://127.0.0.1:6006/v1/traces")
		return stop
	}
	exp, err := otlptracehttp.New(context.Background(), otlptracehttp.WithEndpointURL(endpoint))
	if err != nil {
		slog.Warn("tracing off: the exporter did not start", "err", err)
		return stop
	}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { slog.Warn("tracing: export failed", "err", err) }))
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp), // spans leave in the background: a slow or dead collector never holds up a turn
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("openinference.project.name", "hop-rules"))),
	)
	tracer = tp.Tracer("hop/rules")
	slog.Info("tracing on", "endpoint", u.Redacted())
	return tp.Shutdown
}

// traceHandler is the hooks of one turn of conversation id: a span per step
// while tracing is on, and a log line per step always.
func traceHandler(id string) callbacks.Handler {
	return callbacks.NewHandlerBuilder().
		OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, in callbacks.CallbackInput) context.Context {
			st := &stepStart{began: time.Now()}
			if tracer != nil && info != nil {
				kind, attrs := "CHAIN", []attribute.KeyValue{attribute.String("session.id", id)}
				switch info.Component {
				case components.ComponentOfChatModel:
					kind = "LLM"
					attrs = append(attrs, attribute.String("llm.provider", info.Type), attribute.String("llm.system", info.Type))
					if req, ok := in.(ModelRequest); ok { // the history: the system prompt and the tools are the same every call
						in = "[" + strings.Join(req.History, ",") + "]"
					}
				case components.ComponentOfTool:
					kind = "TOOL"
					attrs = append(attrs, attribute.String("tool.name", info.Name))
				}
				attrs = append(attrs, attribute.String("openinference.span.kind", kind))
				ctx, st.span = tracer.Start(ctx, info.Name, trace.WithAttributes(append(attrs, value("input", in)...)...))
			}
			return context.WithValue(ctx, stepKey{}, st)
		}).
		OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, out callbacks.CallbackOutput) context.Context {
			endStep(ctx, id, info, out, nil)
			return ctx
		}).
		OnErrorFn(func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			endStep(ctx, id, info, nil, err)
			return ctx
		}).
		Build()
}

// endStep closes the step that ctx's start hook opened. A pause reaches the
// hooks as an error, from the wait node and then from the graph: it is
// closed as OK, with what the owner is waited for.
func endStep(ctx context.Context, id string, info *callbacks.RunInfo, out any, err error) {
	st, _ := ctx.Value(stepKey{}).(*stepStart)
	if st == nil || info == nil {
		return
	}
	status := "ok"
	if err != nil {
		status = "error"
		shown, paused := compose.IsInterruptRerunError(err)
		if g, ok := compose.ExtractInterruptInfo(err); ok && len(g.InterruptContexts) > 0 {
			shown, paused = g.InterruptContexts[0].Info, true
		}
		if paused {
			status, out, err = "paused", map[string]any{"paused": shown}, nil
		}
	}
	reply, isModel := out.(ModelReply)
	if st.span != nil {
		if isModel {
			st.span.SetAttributes(modelAttrs(reply)...)
			out = reply.Message
		}
		if err != nil {
			st.span.RecordError(err)
			st.span.SetStatus(codes.Error, err.Error())
		} else {
			st.span.SetAttributes(value("output", out)...)
			st.span.SetStatus(codes.Ok, "")
		}
		st.span.End()
	}
	// No words and no names in the log: those go only to Phoenix.
	line := []any{"conversation_id", id, "step", info.Name, "status", status, "ms", time.Since(st.began).Milliseconds()}
	if isModel {
		u := reply.Usage
		line = append(line, "model", reply.Model, "input_tokens", u.InputTokens, "output_tokens", u.OutputTokens,
			"cache_read_tokens", u.CacheReadTokens, "cache_write_tokens", u.CacheWriteTokens)
	}
	if err != nil {
		line = append(line, "err", err)
	}
	slog.Info("rule flow step", line...)
}

// modelAttrs are a model call's OpenInference fields. The prompt count holds
// the cached part too, as OpenInference counts it: Anthropic's input_tokens
// leaves it out.
func modelAttrs(r ModelReply) []attribute.KeyValue {
	u := r.Usage
	prompt := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	kv := []attribute.KeyValue{
		attribute.String("llm.model_name", r.Model),
		attribute.Int64("llm.token_count.prompt", prompt),
		attribute.Int64("llm.token_count.completion", u.OutputTokens),
		attribute.Int64("llm.token_count.total", prompt+u.OutputTokens),
		attribute.Int64("llm.token_count.prompt_details.cache_read", u.CacheReadTokens),
		attribute.Int64("llm.token_count.prompt_details.cache_write", u.CacheWriteTokens),
		attribute.String("llm.output_messages.0.message.role", "assistant"),
		attribute.String("llm.output_messages.0.message.content", r.Text),
	}
	for i, c := range r.ToolCalls {
		p := fmt.Sprintf("llm.output_messages.0.message.tool_calls.%d.tool_call.", i)
		kv = append(kv, attribute.String(p+"id", c.ID), attribute.String(p+"function.name", c.Name), attribute.String(p+"function.arguments", c.Input))
	}
	return kv
}

// value is input.value or output.value: a string as it is, anything else as
// JSON, with its mime type.
func value(side string, v any) []attribute.KeyValue {
	s, ok := v.(string)
	if !ok {
		b, _ := json.Marshal(v) // Step, a pause or nil: they always encode
		s = string(b)
	}
	mime := "text/plain"
	if json.Valid([]byte(s)) {
		mime = "application/json"
	}
	return []attribute.KeyValue{attribute.String(side+".value", s), attribute.String(side+".mime_type", mime)}
}
