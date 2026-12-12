// Package infrastructure adapts the simulator to the policy module and to the evaluation core
// of the Decision API.
package infrastructure

import (
	"container/list"
	"context"
	"errors"
	"sync"

	decision "github.com/lathief/RiskForge/app/modules/decision/application"
	decisioninfra "github.com/lathief/RiskForge/app/modules/decision/infrastructure"
	policyapp "github.com/lathief/RiskForge/app/modules/policy/application"
	"github.com/lathief/RiskForge/app/modules/simulation/application"
)

const defaultSimulationCacheSize = 64

// DraftLoader is the part of the policy use cases the source needs.
type DraftLoader interface {
	LoadForSimulation(ctx context.Context, id string) (policyapp.Draft, error)
}

var _ DraftLoader = (*policyapp.PolicyService)(nil)

type cachedPrepared struct {
	key      string
	prepared application.Prepared
}

// PolicySource reads a version from the policy module and compiles it with the evaluation core
// the Decision API uses (decisioninfra.NewEvaluablePolicy), so a simulation and a decision
// cannot disagree about the same content. Frozen versions (non-empty checksum) are cached in a
// bounded LRU so repeated backtests skip recompilation; mutable drafts always compile fresh.
type PolicySource struct {
	policies DraftLoader
	mu       sync.Mutex
	maxCache int
	order    *list.List
	items    map[string]*list.Element
}

var _ application.Source = (*PolicySource)(nil)

func NewPolicySource(policies DraftLoader) *PolicySource {
	return &PolicySource{
		policies: policies,
		maxCache: defaultSimulationCacheSize,
		order:    list.New(),
		items:    map[string]*list.Element{},
	}
}

func (s *PolicySource) Prepare(ctx context.Context, versionID string) (application.Prepared, error) {
	d, err := s.policies.LoadForSimulation(ctx, versionID)
	if errors.Is(err, policyapp.ErrVersionNotFound) {
		return application.Prepared{}, application.ErrVersionNotFound
	}
	if err != nil {
		return application.Prepared{}, err
	}
	v := d.Version
	cacheKey := ""
	if v.Checksum != "" {
		cacheKey = v.ID + ":" + v.Checksum
		if hit, ok := s.getCached(cacheKey); ok {
			return hit, nil
		}
	}
	policy, err := decisioninfra.NewEvaluablePolicy(decision.PolicyRef{
		VersionID: v.ID, VersionNumber: v.Number, Checksum: v.Checksum, ProductCode: v.ProductCode, Scope: v.Scope,
	}, d.Content, d.Dictionary)
	if err != nil {
		return application.Prepared{}, err
	}
	prepared := application.Prepared{
		Target: application.Target{
			VersionID: v.ID, VersionNumber: v.Number, Status: string(v.Status), ProductCode: v.ProductCode,
			Scope: v.Scope, Checksum: v.Checksum,
		},
		Policy: policy,
	}
	if cacheKey != "" {
		s.putCached(cacheKey, prepared)
	}
	return prepared, nil
}

func (s *PolicySource) getCached(key string) (application.Prepared, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if el, ok := s.items[key]; ok {
		s.order.MoveToFront(el)
		return el.Value.(*cachedPrepared).prepared, true
	}
	return application.Prepared{}, false
}

func (s *PolicySource) putCached(key string, prepared application.Prepared) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if el, ok := s.items[key]; ok {
		s.order.MoveToFront(el)
		el.Value.(*cachedPrepared).prepared = prepared
		return
	}
	el := s.order.PushFront(&cachedPrepared{key: key, prepared: prepared})
	s.items[key] = el
	for s.order.Len() > s.maxCache {
		back := s.order.Back()
		if back == nil {
			break
		}
		ev := s.order.Remove(back).(*cachedPrepared)
		delete(s.items, ev.key)
	}
}
