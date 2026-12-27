package copilot

import (
	"sync"
	"testing"

	"omnillm/internal/cif"
)

func TestShapeCachePreservesDistinctModelIDs(t *testing.T) {
	provider := &GitHubCopilotProvider{}
	provider.publishShapeCache(0, modelShapeCache{
		"Opaque": {responses: true},
		"opaque": {chat: true},
	})
	adapter := &CopilotAdapter{provider: provider}
	for id, want := range map[string]copilotAPIShape{"  Opaque  ": shapeResponses, "opaque": shapeChat, "OPAQUE": ""} {
		if got := adapter.forRequest(&cif.CanonicalRequest{Model: id}).shape; got != want {
			t.Errorf("model %q resolved to %q, want %q", id, got, want)
		}
	}
}

func TestShapeCacheConcurrentPublishAndLookup(t *testing.T) {
	provider := &GitHubCopilotProvider{}
	adapter := &CopilotAdapter{provider: provider}
	request := &cif.CanonicalRequest{Model: "model"}
	provider.publishShapeCache(0, modelShapeCache{"model": {chat: true}})

	var wg sync.WaitGroup
	for i := range 1000 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			provider.publishShapeCache(0, modelShapeCache{"model": {chat: i%2 != 0, responses: i%2 == 0}})
		}()
		go func() {
			defer wg.Done()
			shape := adapter.forRequest(request).shape
			if shape != shapeChat && shape != shapeResponses {
				t.Errorf("unexpected shape %q", shape)
			}
		}()
	}
	wg.Wait()
}
