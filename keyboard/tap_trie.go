package keyboard

import (
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type compiledTapRule struct {
	target    config.Binding
	mute      bool
	timeout   time.Duration
	immediate bool
}

type tapEdge struct {
	modifiers keys.Modifiers
	child     *tapNode
}

type tapNode struct {
	children             map[keys.Key][]tapEdge
	rule                 *compiledTapRule
	maxSubtreeTimeout    time.Duration
	maxChildTimeout      time.Duration
	maxMutedChildTimeout time.Duration
}

func compileTaps(taps config.Taps, tapDances config.TapDances) *tapNode {
	if len(taps) == 0 && len(tapDances) == 0 {
		return nil
	}
	root := &tapNode{}
	for _, tb := range taps {
		if !validTapSequence(tb.Sequence) {
			continue
		}
		root.insertRule(tb.Sequence, &compiledTapRule{
			target:  cloneBinding(tb.Target),
			mute:    tb.Mute,
			timeout: defaultTapTimeout(tb.Timeout),
		})
	}
	for _, td := range tapDances {
		if !validTapSequence(td.Sequence) || len(td.Targets) != len(td.Sequence) || root.hasEdge(td.Sequence[0]) {
			continue
		}
		root.insertDanceRule(td.Sequence, td.Targets, defaultTapTimeout(td.Timeout))
	}
	if len(root.children) == 0 {
		return nil
	}
	root.finalize()
	return root
}

func validTapSequence(seq []keys.Chord) bool {
	if len(seq) < 2 {
		return false
	}
	for _, chord := range seq {
		if chord.Key == (keys.Key{}) {
			return false
		}
	}
	return true
}

func defaultTapTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return config.DefaultTapTimeout
	}
	return d
}

func (n *tapNode) hasEdge(chord keys.Chord) bool {
	for _, edge := range n.children[chord.Key] {
		if edge.modifiers == chord.Modifiers {
			return true
		}
	}
	return false
}

func (n *tapNode) insertRule(seq []keys.Chord, rule *compiledTapRule) {
	cur := n
	for _, chord := range seq {
		cur = cur.getOrAddChild(chord)
	}
	cur.rule = rule
}

func (n *tapNode) insertDanceRule(seq []keys.Chord, targets []config.Binding, timeout time.Duration) {
	cur := n
	for i, chord := range seq {
		cur = cur.getOrAddChild(chord)
		cur.rule = &compiledTapRule{
			target:    cloneBinding(targets[i]),
			mute:      false,
			timeout:   timeout,
			immediate: true,
		}
	}
}

func (n *tapNode) getOrAddChild(chord keys.Chord) *tapNode {
	if n.children == nil {
		n.children = make(map[keys.Key][]tapEdge)
	}
	for _, edge := range n.children[chord.Key] {
		if edge.modifiers == chord.Modifiers {
			return edge.child
		}
	}
	child := &tapNode{}
	n.children[chord.Key] = append(n.children[chord.Key], tapEdge{
		modifiers: chord.Modifiers,
		child:     child,
	})
	return child
}

func (n *tapNode) finalize() {
	var maxChild time.Duration
	var maxMuted time.Duration
	for key, edges := range n.children {
		for _, edge := range edges {
			edge.child.finalize()
			maxChild = max(maxChild, edge.child.maxSubtreeTimeout)
			childMuted := edge.child.maxMutedChildTimeout
			if edge.child.rule != nil && edge.child.rule.mute {
				childMuted = max(childMuted, edge.child.rule.timeout)
			}
			maxMuted = max(maxMuted, childMuted)
		}
		slices.SortFunc(edges, func(a, b tapEdge) int {
			return compareModifiers(a.modifiers, b.modifiers)
		})
		n.children[key] = edges
	}
	n.maxChildTimeout = maxChild
	n.maxMutedChildTimeout = maxMuted
	n.maxSubtreeTimeout = maxChild
	if n.rule != nil {
		n.maxSubtreeTimeout = max(n.maxSubtreeTimeout, n.rule.timeout)
	}
}

func matchExactModifiers(active, req keys.Modifiers) (keys.Modifiers, bool) {
	consumed, ok := active.Match(req)
	if !ok || active&^consumed != 0 {
		return 0, false
	}
	return consumed, true
}

func (n *tapNode) matchChild(key keys.Key, mods keys.Modifiers, maxGap time.Duration) (*tapNode, keys.Modifiers, bool) {
	for _, edge := range n.children[key] {
		if edge.child.maxSubtreeTimeout == 0 || edge.child.maxSubtreeTimeout < maxGap {
			continue
		}
		if consumed, ok := matchExactModifiers(mods, edge.modifiers); ok {
			return edge.child, consumed, true
		}
	}
	return nil, 0, false
}

func (n *tapNode) isModifierForNextEdge(key keys.Key, mods keys.Modifiers, maxGap time.Duration) bool {
	mod, ok := keys.ModifierOf(key)
	if !ok {
		return false
	}
	if _, _, direct := n.matchChild(key, mods, maxGap); direct {
		return false
	}
	for _, edges := range n.children {
		for _, edge := range edges {
			if edge.child.maxSubtreeTimeout > 0 && edge.child.maxSubtreeTimeout >= maxGap && edge.modifiers.Covers(mod) {
				return true
			}
		}
	}
	return false
}
