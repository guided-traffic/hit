package rpc

import (
	"testing"

	"gitlab.com/gitlab-org/gitaly/v19/proto/go/gitalypb"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestCatalogue(t *testing.T) {
	catalogue, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	for method, want := range map[string]Handling{
		"/gitaly.CommitService/FindCommit":               Read,
		"/gitaly.SmartHTTPService/PostReceivePack":       Vote,
		"/gitaly.ObjectPoolService/CreateObjectPool":     NoVote,
		"/gitaly.RepositoryService/OptimizeRepository":   EachCopy,
		"/gitaly.ServerService/ServerInfo":               Answer,
		"/gitaly.InternalGitaly/WalkRepos":               Answer,
		"/gitaly.HookService/PostReceiveHook":            Reject,
		"/gitaly.InternalGitaly/StorePoolMetadata":       Reject,
		"/gitaly.PraefectInfoService/RepositoryReplicas": Reject,
	} {
		if got := catalogue[method]; got != want {
			t.Errorf("%s = %q, want %q", method, got, want)
		}
	}
}

func TestUnknownRPCs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		op         *gitalypb.OperationMsg
		classified bool
	}{
		{"new read", &gitalypb.OperationMsg{Op: gitalypb.OperationMsg_ACCESSOR}, true},
		{"new write", &gitalypb.OperationMsg{Op: gitalypb.OperationMsg_MUTATOR}, false},
		{"new storage-wide read", &gitalypb.OperationMsg{
			Op: gitalypb.OperationMsg_ACCESSOR, ScopeLevel: gitalypb.OperationMsg_STORAGE,
		}, false},
		{"no annotation", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := &descriptorpb.MethodOptions{}
			if tc.op != nil {
				proto.SetExtension(options, gitalypb.E_OpType, tc.op)
			}
			file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
				Name:        proto.String("made_up.proto"),
				Package:     proto.String("gitaly"),
				Syntax:      proto.String("proto3"),
				MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("Empty")}},
				Service: []*descriptorpb.ServiceDescriptorProto{{
					Name: proto.String("MadeUpService"),
					Method: []*descriptorpb.MethodDescriptorProto{{
						Name:       proto.String("MadeUp"),
						InputType:  proto.String(".gitaly.Empty"),
						OutputType: proto.String(".gitaly.Empty"),
						Options:    options,
					}},
				}},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := classify(file, map[string]Handling{}); (err == nil) != tc.classified {
				t.Errorf("classify() = %v, want classified = %v", err, tc.classified)
			}
		})
	}
}
