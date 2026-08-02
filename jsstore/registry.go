package jsstore

import (
	"context"
	"errors"
	"fmt"
	"grctl/server/natsreg"
	ext "grctl/server/types/external/v1"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/synadia-io/orbit.go/jetstreamext"
	"github.com/vmihailenco/msgpack/v5"
)

// ErrWorkflowTypeNotRegistered is returned when no registry entry exists for a
// workflow type.
var ErrWorkflowTypeNotRegistered = errors.New("workflow type not registered")

// ErrStepNotRegistered is returned when a workflow type exists but does not
// define the requested step.
var ErrStepNotRegistered = errors.New("step not registered")

// RegistryEntry is the durable record of a single workflow type: its structural
// definition plus provenance for debugging. Exactly one entry is retained per
// type via per-subject rollup.
type RegistryEntry struct {
	ext.WorkflowTypeDef
	WorkerID     string    `msgpack:"worker_id"`
	RegisteredAt time.Time `msgpack:"registered_at"`
}

// WorkflowTypeRegistry is the server's durable store of workflow type
// definitions. It lives on the single state stream, one rolled-up subject per
// type, and is the source of truth for what types exist.
type WorkflowTypeRegistry struct {
	js     jetstream.JetStream
	stream jetstream.Stream
}

func NewWorkflowTypeRegistry(js jetstream.JetStream, stream jetstream.Stream) *WorkflowTypeRegistry {
	return &WorkflowTypeRegistry{js: js, stream: stream}
}

// PutTypes writes a worker's whole catalog atomically: either every type
// commits or none do. Each type is published with a per-subject rollup so its
// subject retains exactly the latest definition, keeping storage bounded
// regardless of worker count or restart churn. An empty catalog is a no-op.
func (r *WorkflowTypeRegistry) PutTypes(ctx context.Context, workerID string, defs []ext.WorkflowTypeDef) error {
	if len(defs) == 0 {
		return nil
	}
	for _, def := range defs {
		if err := validateWorkflowTypeDef(def); err != nil {
			return err
		}
	}

	registeredAt := time.Now().UTC()
	msgs := make([]*nats.Msg, 0, len(defs))
	for _, def := range defs {
		entry := RegistryEntry{WorkflowTypeDef: def, WorkerID: workerID, RegisteredAt: registeredAt}
		data, err := msgpack.Marshal(&entry)
		if err != nil {
			return fmt.Errorf("failed to marshal registry entry for type %s: %w", def.Type, err)
		}

		msg := nats.NewMsg(natsreg.Manifest.WorkflowTypeRegistrySubject(def.Type))
		msg.Data = data
		msg.Header.Set(jetstream.MsgRollup, jetstream.MsgRollupSubject)
		msgs = append(msgs, msg)
	}

	batch, err := jetstreamext.NewBatchPublisher(r.js)
	if err != nil {
		return fmt.Errorf("failed to create batch publisher: %w", err)
	}

	for i := 0; i < len(msgs)-1; i++ {
		if err := batch.AddMsg(msgs[i]); err != nil {
			return fmt.Errorf("failed to add registry entry to batch: %w", err)
		}
	}

	if _, err := batch.CommitMsg(ctx, msgs[len(msgs)-1]); err != nil {
		return fmt.Errorf("failed to commit registry batch: %w", err)
	}

	return nil
}

func validateWorkflowTypeDef(def ext.WorkflowTypeDef) error {
	if def.Type == "" {
		return errors.New("workflow type cannot be empty")
	}
	if def.StartStep == "" {
		return fmt.Errorf("workflow type %s has no start step", def.Type)
	}

	seen := make(map[string]struct{}, len(def.Steps))
	startRegistered := false
	for _, step := range def.Steps {
		if step.Name == "" {
			return fmt.Errorf("workflow type %s contains an empty step name", def.Type)
		}
		if _, ok := seen[step.Name]; ok {
			return fmt.Errorf("workflow type %s contains duplicate step %q", def.Type, step.Name)
		}
		seen[step.Name] = struct{}{}
		if step.Name == def.StartStep {
			startRegistered = true
		}
	}
	if !startRegistered {
		return fmt.Errorf("workflow type %s start step %q is not registered", def.Type, def.StartStep)
	}
	return nil
}

// GetType returns the stored definition for one workflow type via direct-get.
// Returns ErrWorkflowTypeNotRegistered if the type has never been registered.
func (r *WorkflowTypeRegistry) GetType(ctx context.Context, wfType ext.WFType) (RegistryEntry, error) {
	subject := natsreg.Manifest.WorkflowTypeRegistrySubject(wfType)
	msg, err := r.stream.GetLastMsgForSubject(ctx, subject)
	if err != nil {
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			return RegistryEntry{}, ErrWorkflowTypeNotRegistered
		}
		return RegistryEntry{}, fmt.Errorf("failed to get registry entry for type %s: %w", wfType, err)
	}

	var entry RegistryEntry
	if err := msgpack.Unmarshal(msg.Data, &entry); err != nil {
		return RegistryEntry{}, fmt.Errorf("failed to unmarshal registry entry for type %s: %w", wfType, err)
	}

	return entry, nil
}

// GetStartStep returns the registered start step and its timeout in
// milliseconds. Returns ErrWorkflowTypeNotRegistered if the type has never
// been registered.
func (r *WorkflowTypeRegistry) GetStartStep(ctx context.Context, wfType ext.WFType) (string, uint32, error) {
	entry, err := r.GetType(ctx, wfType)
	if err != nil {
		return "", 0, err
	}
	for _, step := range entry.Steps {
		if step.Name == entry.StartStep {
			return step.Name, step.TimeoutMS, nil
		}
	}
	return "", 0, fmt.Errorf("workflow type %s start step %q is not registered: %w", wfType, entry.StartStep, ErrStepNotRegistered)
}

// GetStepDef returns the step definition for the given name. Returns
// ErrWorkflowTypeNotRegistered if the type has never been registered and
// ErrStepNotRegistered if the step name is unknown.
func (r *WorkflowTypeRegistry) GetStepDef(ctx context.Context, wfType ext.WFType, stepName string) (ext.StepDef, error) {
	entry, err := r.GetType(ctx, wfType)
	if err != nil {
		return ext.StepDef{}, err
	}
	for _, step := range entry.Steps {
		if step.Name == stepName {
			return step, nil
		}
	}
	return ext.StepDef{}, fmt.Errorf("workflow type %s step %q is not registered: %w", wfType, stepName, ErrStepNotRegistered)
}

// ListTypes returns every registered type. It scans all registry subjects and
// is intended for operators and debugging, not any hot path.
func (r *WorkflowTypeRegistry) ListTypes(ctx context.Context) ([]RegistryEntry, error) {
	subject := natsreg.Manifest.WorkflowTypeRegistryListenerPattern()
	streamName := natsreg.Manifest.StateStreamName()
	msgs, err := jetstreamext.GetLastMsgsFor(ctx, r.js, streamName, []string{subject})
	if err != nil {
		return nil, fmt.Errorf("failed to scan registry entries: %w", err)
	}

	var entries []RegistryEntry
	for msg, err := range msgs {
		if errors.Is(err, jetstreamext.ErrNoMessages) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read registry entry: %w", err)
		}

		var entry RegistryEntry
		if err := msgpack.Unmarshal(msg.Data, &entry); err != nil {
			return nil, fmt.Errorf("failed to unmarshal registry entry: %w", err)
		}
		entries = append(entries, entry)
	}

	return entries, nil
}
