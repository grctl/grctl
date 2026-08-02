package external

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
)

func TestRegisterCmd_RoundTrip(t *testing.T) {
	cmd := Command{
		ID:        NewCmdID(),
		Kind:      CmdKindWorkerRegister,
		Timestamp: time.Now().UTC().Truncate(time.Millisecond),
		SenderID:  "w:abc123",
		Msg: &RegisterCmd{
			WorkerID: "w:abc123@host",
			Types: []WorkflowTypeDef{
				{
					Type:      WFType("order_wf"),
					StartStep: "start",
					Steps:     []StepDef{{Name: "start"}, {Name: "reserve"}, {Name: "charge", External: true}, {Name: "approve", External: true}},
					Queries:   []string{"status"},
				},
				{
					Type:      WFType("payment_wf"),
					StartStep: "begin",
					Steps:     []StepDef{{Name: "begin"}, {Name: "authorize"}},
				},
			},
		},
	}

	data, err := msgpack.Marshal(&cmd)
	require.NoError(t, err)

	var decoded Command
	require.NoError(t, msgpack.Unmarshal(data, &decoded))

	require.Equal(t, cmd.ID, decoded.ID)
	require.Equal(t, CmdKindWorkerRegister, decoded.Kind)
	require.True(t, cmd.Timestamp.Equal(decoded.Timestamp))

	register, ok := decoded.Msg.(*RegisterCmd)
	require.True(t, ok, "decoded message must be *RegisterCmd")
	require.Equal(t, cmd.Msg, register)
}

func TestRegisterCmd_EmptyCatalogRoundTrip(t *testing.T) {
	cmd := Command{
		ID:        NewCmdID(),
		Kind:      CmdKindWorkerRegister,
		Timestamp: time.Now().UTC().Truncate(time.Millisecond),
		SenderID:  "w:empty",
		Msg:       &RegisterCmd{WorkerID: "w:empty@host"},
	}

	data, err := msgpack.Marshal(&cmd)
	require.NoError(t, err)

	var decoded Command
	require.NoError(t, msgpack.Unmarshal(data, &decoded))

	register, ok := decoded.Msg.(*RegisterCmd)
	require.True(t, ok)
	require.Equal(t, "w:empty@host", register.WorkerID)
	require.Empty(t, register.Types)
}

func TestCommand_SenderID_RoundTrip(t *testing.T) {
	cmd := Command{
		ID:        NewCmdID(),
		Kind:      CmdKindRunCancel,
		Timestamp: time.Now().UTC().Truncate(time.Millisecond),
		SenderID:  "c:01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Msg:       &CancelCmd{WFID: WFID("wf-123"), Reason: "test"},
	}

	data, err := msgpack.Marshal(&cmd)
	require.NoError(t, err)

	var decoded Command
	require.NoError(t, msgpack.Unmarshal(data, &decoded))

	require.Equal(t, cmd.SenderID, decoded.SenderID)
}

func TestStepDef_RoundTrip(t *testing.T) {
	def := StepDef{Name: "order_placed", TimeoutMS: 5000, External: true}

	data, err := msgpack.Marshal(&def)
	require.NoError(t, err)

	var decoded StepDef
	require.NoError(t, msgpack.Unmarshal(data, &decoded))
	require.Equal(t, def, decoded)
}

func TestStepDef_Defaults(t *testing.T) {
	def := StepDef{Name: "no_timeout"}

	data, err := msgpack.Marshal(&def)
	require.NoError(t, err)

	var decoded StepDef
	require.NoError(t, msgpack.Unmarshal(data, &decoded))
	require.Equal(t, def.Name, decoded.Name)
	require.Equal(t, uint32(0), decoded.TimeoutMS)
}

func TestWorkflowTypeDef_WithStepDefs_RoundTrip(t *testing.T) {
	def := WorkflowTypeDef{
		Type:      WFType("order_wf"),
		StartStep: "start",
		Steps:     []StepDef{{Name: "start", TimeoutMS: 10000}, {Name: "reserve"}, {Name: "charge"}, {Name: "approve", TimeoutMS: 3000, External: true}},
		Queries:   []string{"status"},
	}

	data, err := msgpack.Marshal(&def)
	require.NoError(t, err)

	var decoded WorkflowTypeDef
	require.NoError(t, msgpack.Unmarshal(data, &decoded))
	require.Equal(t, def, decoded)
}

func TestCommand_EmptySenderID_EncodeError(t *testing.T) {
	cmd := Command{
		ID:        NewCmdID(),
		Kind:      CmdKindRunCancel,
		Timestamp: time.Now().UTC(),
		SenderID:  "", // deliberately empty
		Msg:       &CancelCmd{WFID: WFID("wf-123")},
	}

	_, err := msgpack.Marshal(&cmd)
	require.Error(t, err)
	require.Contains(t, err.Error(), "sender ID cannot be empty")
}
