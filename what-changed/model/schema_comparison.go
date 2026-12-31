package model

import (
	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/low"
	"github.com/pb33f/libopenapi/datamodel/low/base"
	"github.com/pb33f/libopenapi/index"
	"runtime"
	"sync"
	"sync/atomic"
)

// Each report owns its visited pairs. Candidate scores are shared within one
// public comparison, but scoring never marks a pair visited in the report.
type schemaComparison struct {
	documentComparison
	authored  map[*yaml.Node]*yaml.Node // read-only within the current normalized sibling subtree
	visited   map[schemaComparisonPair]struct{}
	inherited map[schemaComparisonPair]struct{}
	previous  map[schemaComparisonPair]struct{}
	scores    *schemaScores
	scoring   *schemaScoring
	serial    bool
	inOrder   bool // pair composition entries without scoring them
	candidate bool // this comparison is itself a score
	pending   int  // pairs a candidate has scored, not yet in its scores
	compared  int  // schemas a candidate has compared, not yet in its scores
}

// maxScoredPairs bounds how many pairs of allOf, anyOf and oneOf entries one comparison may score to find which
// entry on the left became which on the right. The pairs multiply: every changed entry is scored against every
// changed entry on the other side, and so are the entries inside them. The longest list seen in a real document
// has 69 entries, so not even 5,000 pairs if every one of them changed.
const maxScoredPairs = 1 << 16

// How many schemas may be compared to score those pairs, in one comparison and in all of a document. A pair is
// scored with everything inside it, so a few entries that refer to a large schema are as much work as many entries,
// and every operation that refers to a list has it scored again.
const (
	maxScoredSchemas         = 1 << 18
	maxDocumentScoredSchemas = 1 << 20
)

type schemaScores struct {
	sync.RWMutex
	values   map[schemaScorePair]schemaScore
	pairs    int
	compared atomic.Int64
}

// documentScores is how many schemas the finished comparisons of a document compared for their scores. One that is
// past its own limit counts for that limit, so the sum never depends on which of them finished first.
type documentScores struct {
	compared atomic.Int64
	limit    int64
}

func (d *documentScores) within(more int64) bool {
	return d == nil || d.compared.Load()+min(more, maxScoredSchemas) <= d.limit
}

// mayCompare reports whether a candidate can compare two more schemas.
func (c *schemaComparison) mayCompare(l, r *base.SchemaProxy) bool {
	c.compared++
	for _, proxy := range []*base.SchemaProxy{l, r} {
		if proxy == nil {
			continue
		}
		if schema := proxy.Schema(); schema != nil {
			// long lists take time as well, if far less for each value.
			c.compared += (len(schema.Enum.Value) + len(schema.Required.Value)) / 32
		}
	}
	return !c.spent(int64(c.compared))
}

// spent reports whether scoring is past its limit with more schemas compared. What is scored after that is not used.
func (c *schemaComparison) spent(more int64) bool {
	compared := c.scores.compared.Load() + more
	return compared > maxScoredSchemas || !c.document.within(compared)
}

// spend counts pairs that are about to be scored, and reports whether the comparison is still within its limit.
func (s *schemaScores) spend(pairs int) bool {
	s.Lock()
	defer s.Unlock()
	s.pairs += pairs
	return s.pairs <= maxScoredPairs
}

// within reports whether the comparison would keep to its limit with more pairs scored.
func (s *schemaScores) within(more int) bool {
	s.RLock()
	defer s.RUnlock()
	return s.pairs+more <= maxScoredPairs
}

// compareFromStart compares two schemas that are not part of a larger comparison. When there turn out to be too
// many composition entries to score, it starts again and pairs them in order, so the report never depends on
// which pairs the workers had scored by then. CompareDocumentsWithOptions does the same for a whole document.
func (c schemaComparison) compareFromStart(l, r *base.SchemaProxy, distinct bool) *SchemaChanges {
	c.inOrder = c.inOrder || c.pairInOrder
	scored := c
	changes := scored.compareSchemaPair(l, r, distinct)
	if scored.scores == nil {
		return changes
	}
	compared := scored.scores.compared.Load()
	if c.document != nil {
		c.document.compared.Add(min(compared, maxScoredSchemas))
	}
	if scored.scores.within(0) && compared <= maxScoredSchemas || !c.document.within(0) {
		return changes
	}
	c.inOrder = true
	return c.compareSchemaPair(l, r, distinct)
}

// mayScore reports whether this many more pairs of composition entries can be scored.
func (c *schemaComparison) mayScore(pairs int) bool {
	if c.scores == nil {
		c.scores = new(schemaScores)
	}
	if c.candidate {
		// two workers can score the same candidate at once. It counts when its score is kept, and so only once.
		c.pending += pairs
		return c.scores.within(c.pending)
	}
	return c.scores.spend(pairs)
}

// branch compares independent siblings with bounded workers. Forks read the
// parent's fixed visited set and keep private deltas. Reconcile in report order;
// replay an overlapping fork serially to retain one stable location per pair.
// Each worker remembers its earlier siblings so shared subtrees are expanded
// at most once per worker, rather than once per sibling.
func (c *schemaComparison) branch(count int, task func(int, *schemaComparison)) {
	if c.serial || count < 2 || runtime.GOMAXPROCS(0) == 1 {
		for i := range count {
			task(i, c)
		}
		return
	}
	if c.scores == nil {
		c.scores = new(schemaScores)
	}
	deltas := make([]map[schemaComparisonPair]struct{}, count)
	workers := min(count, runtime.GOMAXPROCS(0), 4)
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fork := schemaComparison{documentComparison: c.documentComparison, authored: c.authored, inherited: c.visited, scores: c.scores, serial: true, inOrder: c.inOrder}
			for i := worker; i < count; i += workers {
				fork.visited = nil
				task(i, &fork)
				deltas[i] = fork.visited
				if len(fork.visited) > 0 {
					if fork.previous == nil {
						fork.previous = make(map[schemaComparisonPair]struct{})
					}
					for pair := range fork.visited {
						fork.previous[pair] = struct{}{}
					}
				}
			}
		}()
	}
	wg.Wait()
	for i, delta := range deltas {
		overlap := false
		for pair := range delta {
			if _, exists := c.visited[pair]; exists {
				overlap = true
				break
			}
		}
		if overlap {
			c.serial = true
			task(i, c)
			c.serial = false
			continue
		}
		if len(delta) > 0 {
			if c.visited == nil {
				c.visited = delta
			} else {
				for pair := range delta {
					c.visited[pair] = struct{}{}
				}
			}
		}
	}
}

// Active scores belong to one traversal. A recursion cut must not publish a
// context-dependent partial score for another candidate to reuse.
type schemaScoring struct {
	active map[schemaScorePair]struct{}
	cycles uint64
}

type schemaComparisonPair struct {
	left, right *yaml.Node
}

type schemaScoreProxy struct {
	node      *yaml.Node
	index     *index.SpecIndex
	reference string
	isRef     bool
}

type schemaScorePair struct {
	left, right schemaScoreProxy
}

type schemaScore struct {
	total, breaking int
}

type schemaCompositionTask struct {
	left, right []low.ValueReference[*base.SchemaProxy]
	label       string
	result      *[]*SchemaChanges
	changes     []*Change
}

func (c *schemaComparison) compareCompositions(tasks []schemaCompositionTask, changes *[]*Change) {
	active := tasks[:0]
	for _, task := range tasks {
		if len(task.left) > 0 || len(task.right) > 0 {
			active = append(active, task)
		}
	}
	c.branch(len(active), func(i int, branch *schemaComparison) {
		task := &active[i]
		*task.result = nil
		task.changes = nil
		branch.extractSchemaChanges(task.left, task.right, task.label, task.result, &task.changes)
	})
	for _, task := range active {
		*changes = append(*changes, task.changes...)
	}
}

func schemaScoreIdentity(proxy *base.SchemaProxy) schemaScoreProxy {
	if proxy == nil {
		return schemaScoreProxy{}
	}
	return schemaScoreProxy{schemaDefinitionNode(proxy), proxy.GetIndex(), proxy.GetReference(), proxy.IsReference()}
}

func (c *schemaComparison) score(left, right *base.SchemaProxy) schemaScore {
	pair := schemaScorePair{schemaScoreIdentity(left), schemaScoreIdentity(right)}
	if c.scores != nil {
		c.scores.RLock()
		score, exists := c.scores.values[pair]
		spent := c.scores.pairs > maxScoredPairs
		c.scores.RUnlock()
		// past the limit the comparison starts again without scores, so there is no use for another one.
		if exists || spent || c.spent(0) {
			return score
		}
	}
	if c.scoring == nil {
		c.scoring = &schemaScoring{active: make(map[schemaScorePair]struct{})}
	}
	if _, active := c.scoring.active[pair]; active {
		c.scoring.cycles++
		return schemaScore{}
	}
	c.scoring.active[pair] = struct{}{}
	defer delete(c.scoring.active, pair)
	cycles := c.scoring.cycles
	if c.scores == nil {
		c.scores = new(schemaScores)
	}
	// Each candidate must see a complete comparison, independent of earlier
	// candidates and report placement. Keep only its counts, not its report nodes.
	candidate := schemaComparison{documentComparison: c.documentComparison, authored: c.authored, scores: c.scores, scoring: c.scoring, serial: true, candidate: true}
	candidate.omitUses = true
	var score schemaScore
	if changes := candidate.compareSchemas(left, right); changes != nil {
		score = schemaScore{changes.TotalChanges(), changes.TotalBreakingChanges()}
	}
	c.scores.Lock()
	defer c.scores.Unlock()
	kept, exists := c.scores.values[pair]
	if !exists {
		kept = score
		c.scores.pairs += candidate.pending
		c.scores.compared.Add(int64(candidate.compared))
		if c.scoring.cycles == cycles {
			if c.scores.values == nil {
				c.scores.values = make(map[schemaScorePair]schemaScore)
			}
			c.scores.values[pair] = score
		}
	}
	return kept
}

func (c *schemaComparison) visit(left, right *base.SchemaProxy) bool {
	pair := schemaComparisonPair{schemaDefinitionNode(left), schemaDefinitionNode(right)}
	if _, exists := c.visited[pair]; exists {
		return false
	}
	if _, exists := c.inherited[pair]; exists {
		return false
	}
	if _, exists := c.previous[pair]; exists {
		return false
	}
	if c.visited == nil {
		c.visited = make(map[schemaComparisonPair]struct{})
	}
	c.visited[pair] = struct{}{}
	return true
}

// The sibling transformer clones the keywords beside a reference into the
// first allOf member. Relate copied schemas to the exact original node, even
// when every field in the document shares a line.
func (c *schemaComparison) bindSiblings(sources map[*yaml.Node]*yaml.Node, p *base.SchemaProxy, member *yaml.Node) {
	source := p.TransformedRef
	if parent := c.authored[source]; parent != nil {
		source = parent
	}
	sources[member] = source
	for key, child := range keywordFields(member) {
		if len(child.Content) > 0 {
			bindSiblingTree(sources, child, usageField(source, key))
		}
	}
}

func bindSiblingTree(sources map[*yaml.Node]*yaml.Node, copied, source *yaml.Node) {
	if source == nil || source.Kind != copied.Kind || len(source.Content) != len(copied.Content) {
		return
	}
	if copied.Kind == yaml.MappingNode {
		sources[copied] = source
	}
	for i, child := range copied.Content {
		if len(child.Content) > 0 {
			bindSiblingTree(sources, child, source.Content[i])
		}
	}
}
