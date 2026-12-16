// Package rpc decides how hit handles each RPC of the Gitaly API.
package rpc

import (
	"fmt"

	"gitlab.com/gitlab-org/gitaly/v19/proto/go/gitalypb"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// Handling is the way hit serves an RPC.
type Handling string

const (
	// Read goes to one current copy.
	Read Handling = "read"
	// Vote goes to all current copies, which vote on the change.
	Vote Handling = "vote"
	// NoVote changes data without voting, so hit has to compare the copies itself.
	NoVote Handling = "no-vote"
	// EachCopy is maintenance that every copy runs on its own.
	EachCopy Handling = "each-copy"
	// AnyNode does not touch repositories, so any node can serve it.
	AnyNode Handling = "any-node"
	// Answer is served by hit for the storage as a whole.
	Answer Handling = "answer"
	// Reject is not available to clients.
	Reject Handling = "reject"
)

// rejectedServices are internal to Gitaly or exist only in Praefect.
var rejectedServices = map[protoreflect.Name]bool{
	// Only called by gitaly-hooks over a node's local socket. Exposed, they would let a client fake a push.
	"HookService":         true,
	"InternalGitaly":      true,
	"PartitionService":    true, // removed in 19.7
	"PraefectInfoService": true,
	"RefTransaction":      true,
}

// explicit lists every RPC whose handling does not follow from its annotation alone.
var explicit = map[string]Handling{
	"BackupService/ReadLatestBackupID":   AnyNode,
	"BackupService/WriteBackupID":        AnyNode,
	"RemoteService/FindRemoteRepository": AnyNode,

	"InternalGitaly/WalkRepos":      Answer, // used by gitaly-backup restore
	"ServerService/DiskStatistics":  Answer,
	"ServerService/ReadinessCheck":  Answer,
	"ServerService/ServerInfo":      Answer,
	"ServerService/ServerSignature": Answer,

	"ObjectPoolService/CreateObjectPool": NoVote,
	"ObjectPoolService/DeleteObjectPool": NoVote,

	"CleanupService/ApplyBfgObjectMapStream":         Vote,
	"CleanupService/RewriteHistory":                  Vote,
	"CommitService/CommitLanguages":                  Vote,
	"ConflictsService/ResolveConflicts":              Vote,
	"ObjectPoolService/DisconnectGitAlternates":      Vote,
	"ObjectPoolService/FetchIntoObjectPool":          Vote,
	"ObjectPoolService/LinkRepositoryToObjectPool":   Vote,
	"OperationService/UserApplyPatch":                Vote,
	"OperationService/UserCherryPick":                Vote,
	"OperationService/UserCommitFiles":               Vote,
	"OperationService/UserCreateBranch":              Vote,
	"OperationService/UserCreateTag":                 Vote,
	"OperationService/UserDeleteBranch":              Vote,
	"OperationService/UserDeleteTag":                 Vote,
	"OperationService/UserFFBranch":                  Vote,
	"OperationService/UserMergeBranch":               Vote,
	"OperationService/UserMergeToRef":                Vote,
	"OperationService/UserRebaseConfirmable":         Vote,
	"OperationService/UserRebaseToRef":               Vote,
	"OperationService/UserRevert":                    Vote,
	"OperationService/UserSquash":                    Vote,
	"OperationService/UserUpdateBranch":              Vote,
	"OperationService/UserUpdateSubmodule":           Vote,
	"RefService/DeleteRefs":                          Vote,
	"RefService/UpdateReferences":                    Vote,
	"RepositoryService/CreateFork":                   Vote,
	"RepositoryService/CreateRepository":             Vote,
	"RepositoryService/CreateRepositoryFromBundle":   Vote,
	"RepositoryService/CreateRepositoryFromSnapshot": Vote,
	"RepositoryService/CreateRepositoryFromURL":      Vote,
	"RepositoryService/FetchBundle":                  Vote,
	"RepositoryService/FetchRemote":                  Vote,
	"RepositoryService/FetchSourceBranch":            Vote,
	"RepositoryService/RemoveRepository":             Vote,
	"RepositoryService/ReplicateRepository":          Vote,
	"RepositoryService/RestoreCustomHooks":           Vote,
	"RepositoryService/RestoreRepository":            Vote,
	"RepositoryService/SetCustomHooks":               Vote,
	"RepositoryService/WriteRef":                     Vote,
	"SSHService/SSHReceivePack":                      Vote,
	"SmartHTTPService/PostReceivePack":               Vote,
}

// Catalogue returns the handling of every RPC in the Gitaly API, keyed by full method name such as
// "/gitaly.RefService/UpdateReferences". It fails if an RPC is not classified.
func Catalogue() (map[string]Handling, error) {
	catalogue := map[string]Handling{}
	var err error
	protoregistry.GlobalFiles.RangeFilesByPackage("gitaly", func(file protoreflect.FileDescriptor) bool {
		err = classify(file, catalogue)
		return err == nil
	})
	return catalogue, err
}

func classify(file protoreflect.FileDescriptor, catalogue map[string]Handling) error {
	for i := range file.Services().Len() {
		service := file.Services().Get(i)
		for j := range service.Methods().Len() {
			method := service.Methods().Get(j)
			handling, ok := handlingOf(service, method)
			if !ok {
				return fmt.Errorf("%s is not classified, add it to internal/rpc", method.FullName())
			}
			catalogue[fmt.Sprintf("/%s/%s", service.FullName(), method.Name())] = handling
		}
	}
	return nil
}

func handlingOf(service protoreflect.ServiceDescriptor, method protoreflect.MethodDescriptor) (Handling, bool) {
	if handling, ok := explicit[fmt.Sprintf("%s/%s", service.Name(), method.Name())]; ok {
		return handling, true
	}
	if rejectedServices[service.Name()] {
		return Reject, true
	}

	op, _ := proto.GetExtension(method.Options(), gitalypb.E_OpType).(*gitalypb.OperationMsg)
	if op.GetScopeLevel() != gitalypb.OperationMsg_REPOSITORY {
		return "", false
	}
	switch op.GetOp() {
	case gitalypb.OperationMsg_ACCESSOR:
		return Read, true
	case gitalypb.OperationMsg_MAINTENANCE:
		return EachCopy, true
	default:
		// A write must be classified by hand: whether Gitaly votes on it is not annotated.
		return "", false
	}
}
