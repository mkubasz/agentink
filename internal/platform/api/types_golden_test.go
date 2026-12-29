package api

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"testing"
	"time"
)

var updateTypes = flag.Bool("update-types", false, "rewrite testdata/types.golden.json")

// goldenTypes lists the wire types of types.go; each is marshaled empty and
// filled, so the field names, order, omitempty and nil-versus-empty slices of
// every type stay byte-identical when the declarations move between files.
func goldenTypes() []struct {
	name string
	zero any
} {
	return []struct {
		name string
		zero any
	}{
		{"Project", Project{}},
		{"RegisterProjectRequest", RegisterProjectRequest{}},
		{"AskRequest", AskRequest{}},
		{"AskResponse", AskResponse{}},
		{"InboxRow", InboxRow{}},
		{"Question", Question{}},
		{"Device", Device{}},
		{"Profile", Profile{}},
		{"ProfileList", ProfileList{}},
		{"CreateProfileRequest", CreateProfileRequest{}},
		{"AddDeviceRequest", AddDeviceRequest{}},
		{"AddDeviceResponse", AddDeviceResponse{}},
		{"Status", Status{}},
		{"Error", Error{}},
		{"AnswerField", AnswerField{}},
		{"ConfirmAnswerRequest", ConfirmAnswerRequest{}},
		{"WithdrawQuestionRequest", WithdrawQuestionRequest{}},
		{"ConfirmBatchItem", ConfirmBatchItem{}},
		{"ConfirmBatchRequest", ConfirmBatchRequest{}},
		{"BatchItemError", BatchItemError{}},
		{"ConfirmBatchResponse", ConfirmBatchResponse{}},
		{"ConfirmBatchErrorResponse", ConfirmBatchErrorResponse{}},
		{"EventStreamMessage", EventStreamMessage{}},
		{"RetryDeliveryResponse", RetryDeliveryResponse{}},
		{"SpecTask", SpecTask{}},
		{"SpecSummary", SpecSummary{}},
		{"SpecAgentContext", SpecAgentContext{}},
		{"SpecDetail", SpecDetail{}},
		{"MoveSpecRequest", MoveSpecRequest{}},
		{"SetSpecLevelRequest", SetSpecLevelRequest{}},
		{"RegisterSpecRequest", RegisterSpecRequest{}},
		{"LogSpecRequest", LogSpecRequest{}},
		{"PlanItem", PlanItem{}},
		{"PlanView", PlanView{}},
		{"CreatePlanRequest", CreatePlanRequest{}},
		{"UpdatePlanRequest", UpdatePlanRequest{}},
		{"PlanResponse", PlanResponse{}},
		{"StageDefinition", StageDefinition{}},
		{"TransitionRule", TransitionRule{}},
		{"WorkflowLevelRule", WorkflowLevelRule{}},
		{"WorkflowDefinition", WorkflowDefinition{}},
		{"WorkflowStageContent", WorkflowStageContent{}},
		{"WorkflowContent", WorkflowContent{}},
		{"ProjectWorkflow", ProjectWorkflow{}},
		{"WorkflowsResponse", WorkflowsResponse{}},
		{"WorkflowPreset", WorkflowPreset{}},
		{"WorkflowPresetsResponse", WorkflowPresetsResponse{}},
		{"SaveWorkflowRequest", SaveWorkflowRequest{}},
		{"SaveWorkflowPresetRequest", SaveWorkflowPresetRequest{}},
		{"SyncWorkflowSkillsRequest", SyncWorkflowSkillsRequest{}},
		{"SyncWorkflowSkillsResponse", SyncWorkflowSkillsResponse{}},
		{"TransformPromptRequest", TransformPromptRequest{}},
		{"TransformPromptResponse", TransformPromptResponse{}},
		{"GenerateVillageRequest", GenerateVillageRequest{}},
		{"VillageStyleInfo", VillageStyleInfo{}},
		{"VillageThemeInfo", VillageThemeInfo{}},
		{"VillageTile", VillageTile{}},
		{"VillageBuilding", VillageBuilding{}},
		{"VillageLayout", VillageLayout{}},
		{"ProjectVillage", ProjectVillage{}},
		{"VillagesResponse", VillagesResponse{}},
		{"KeyAction", KeyAction{}},
		{"PendingPermission", PendingPermission{}},
		{"ProfileSummary", ProfileSummary{}},
		{"SkillPreviewItem", SkillPreviewItem{}},
		{"MissionPreviewRequest", MissionPreviewRequest{}},
		{"MissionPreviewResponse", MissionPreviewResponse{}},
		{"WorktreePreview", WorktreePreview{}},
		{"LaunchMissionRequest", LaunchMissionRequest{}},
		{"MissionWait", MissionWait{}},
		{"MissionWorktree", MissionWorktree{}},
		{"WorktreeRefusal", WorktreeRefusal{}},
		{"WorktreeReason", WorktreeReason{}},
		{"MissionSubagentView", MissionSubagentView{}},
		{"MissionShellView", MissionShellView{}},
		{"MissionView", MissionView{}},
		{"FocusMissionResponse", FocusMissionResponse{}},
		{"SendMissionInputRequest", SendMissionInputRequest{}},
		{"SendMissionInputResponse", SendMissionInputResponse{}},
		{"RegisterMissionRequest", RegisterMissionRequest{}},
		{"RegisterMissionResponse", RegisterMissionResponse{}},
		{"ReopenMissionRequest", ReopenMissionRequest{}},
		{"RequeueMissionRequest", RequeueMissionRequest{}},
		{"ClippedText", ClippedText{}},
		{"MissionActivity", MissionActivity{}},
		{"OriginSeq", OriginSeq{}},
		{"MissionActivityPage", MissionActivityPage{}},
		{"MissionChangedFile", MissionChangedFile{}},
		{"MissionChangesResponse", MissionChangesResponse{}},
		{"ReviewComment", ReviewComment{}},
		{"MissionReview", MissionReview{}},
		{"DeliverReviewRequest", DeliverReviewRequest{}},
		{"MissionReviewsResponse", MissionReviewsResponse{}},
		{"ReviewCommentPlace", ReviewCommentPlace{}},
		{"PutReviewCommentRequest", PutReviewCommentRequest{}},
		{"FinishReviewRequest", FinishReviewRequest{}},
		{"FinishReviewResponse", FinishReviewResponse{}},
		{"AttachmentResponse", AttachmentResponse{}},
		{"FileContentResponse", FileContentResponse{}},
		{"FileSearchItem", FileSearchItem{}},
		{"FileSearchResponse", FileSearchResponse{}},
		{"PickFolderResponse", PickFolderResponse{}},
		{"InstallProjectRequest", InstallProjectRequest{}},
		{"InstallProjectResponse", InstallProjectResponse{}},
	}
}

func fill(v reflect.Value) {
	if fillScalar(v) {
		return
	}

	switch v.Kind() { //nolint:exhaustive // only the kinds the wire types use
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Slice:
		fillSlice(v)
	case reflect.Map:
		fillMap(v)
	case reflect.Struct:
		fillStruct(v)
	default:
		if v.Kind() == reflect.Interface {
			v.Set(reflect.ValueOf("x"))
		}
	}
}

func fillScalar(v reflect.Value) bool {
	switch v.Kind() { //nolint:exhaustive // only the kinds the wire types use
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	default:
		return false
	}

	return true
}

func fillSlice(v reflect.Value) {
	if v.Type() == reflect.TypeFor[json.RawMessage]() {
		v.Set(reflect.ValueOf(json.RawMessage(`{"k":1}`)))

		return
	}

	s := reflect.MakeSlice(v.Type(), 1, 1)
	fill(s.Index(0))
	v.Set(s)
}

func fillMap(v reflect.Value) {
	m := reflect.MakeMap(v.Type())
	k := reflect.New(v.Type().Key()).Elem()
	fill(k)

	e := reflect.New(v.Type().Elem()).Elem()
	fill(e)
	m.SetMapIndex(k, e)
	v.Set(m)
}

func fillStruct(v reflect.Value) {
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))

		return
	}

	for i := range v.NumField() {
		if v.Type().Field(i).IsExported() {
			fill(v.Field(i))
		}
	}
}

func TestTypes_Golden(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	for _, gt := range goldenTypes() {
		zero, err := json.Marshal(gt.zero)
		if err != nil {
			t.Fatalf("%s zero: %v", gt.name, err)
		}

		pv := reflect.New(reflect.TypeOf(gt.zero))
		fill(pv.Elem())

		full, err := json.Marshal(pv.Interface())
		if err != nil {
			t.Fatalf("%s filled: %v", gt.name, err)
		}

		out.WriteString(gt.name + " zero   " + string(zero) + "\n")
		out.WriteString(gt.name + " filled " + string(full) + "\n")
	}

	const path = "testdata/types.golden.json"
	if *updateTypes {
		if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(want, out.Bytes()) {
		t.Fatalf("wire JSON of the api types changed; see %s", path)
	}
}
