package main

import (
	"testing"

	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/broker"
)

// The sending identity must sync its directory from busd, or agents enrolled after monitor-init
// cannot be sent to.
func TestTheSenderSyncsItsDirectory(t *testing.T) {
	config := senderConfig("monitor@alice", t.TempDir(), t.TempDir(), &broker.Transport{}, nil)
	if config.DirectoryLink == nil {
		t.Fatal("the sender has no DirectoryLink")
	}
	if config.ChannelLink == nil || config.Directory == nil {
		t.Fatal("the sender lost its channel link or directory")
	}
}
