package jsstore

import (
	"testing"

	ext "grctl/server/types/external/v1"

	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
)

func TestValidateWorkflowTypeDef(t *testing.T) {
	tests := []struct {
		name string
		def  ext.WorkflowTypeDef
		want string
	}{
		{
			name: "empty type",
			def:  ext.WorkflowTypeDef{StartStep: "start", Steps: []ext.StepDef{{Name: "start"}}},
			want: "workflow type cannot be empty",
		},
		{
			name: "missing start step",
			def:  ext.WorkflowTypeDef{Type: "order", Steps: []ext.StepDef{{Name: "start"}}},
			want: "has no start step",
		},
		{
			name: "unregistered start step",
			def:  ext.WorkflowTypeDef{Type: "order", StartStep: "start", Steps: []ext.StepDef{{Name: "other"}}},
			want: "start step",
		},
		{
			name: "empty step name",
			def:  ext.WorkflowTypeDef{Type: "order", StartStep: "start", Steps: []ext.StepDef{{Name: "start"}, {}}},
			want: "empty step name",
		},
		{
			name: "duplicate step name",
			def:  ext.WorkflowTypeDef{Type: "order", StartStep: "start", Steps: []ext.StepDef{{Name: "start"}, {Name: "start"}}},
			want: "duplicate step",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateWorkflowTypeDef(tt.def)
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestValidateWorkflowTypeDef_Valid(t *testing.T) {
	err := validateWorkflowTypeDef(ext.WorkflowTypeDef{
		Type:      "order",
		StartStep: "start",
		Steps: []ext.StepDef{
			{Name: "start"},
			{Name: "approve", External: true},
		},
	})
	require.NoError(t, err)
}

func TestRegistryEntry_DecodesLegacyStepsAsEmpty(t *testing.T) {
	legacy := struct {
		ext.WorkflowTypeDef
	}{
		WorkflowTypeDef: ext.WorkflowTypeDef{
			Type:      "order",
			StartStep: "start",
		},
	}

	data, err := msgpack.Marshal(&struct {
		Type      ext.WFType `msgpack:"type"`
		StartStep string     `msgpack:"start_step"`
		Steps     []string   `msgpack:"steps"`
	}{
		Type:      legacy.Type,
		StartStep: legacy.StartStep,
		Steps:     []string{"start", "process"},
	})
	require.NoError(t, err)

	var decoded RegistryEntry
	require.NoError(t, msgpack.Unmarshal(data, &decoded))
	require.Equal(t, ext.WFType("order"), decoded.Type)
	require.Empty(t, decoded.Steps)
}
