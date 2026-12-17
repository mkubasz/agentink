package duckindex

import (
	"sort"

	"github.com/mkubasz/agentink/internal/platform/api"
)

type clusterMeta struct {
	Label   string
	Summary string
	SpecID  string
}

type graphAssemblyInput struct {
	Engine           string
	DuckPGQAvailable bool
	DuckPGQError     string
	ScopeKind        string
	ScopeID          string
	SourceFilter     string
	PlanID           string
	SpecID           string
	MissionID        string
	ScoutID          string
	Decisions        []api.KnowledgeNode
	Edges            graphEdgeSet
	ClusterMeta      map[string]clusterMeta
}

type decisionFacetStats struct {
	decisionIDs   map[string]struct{}
	enrichedCount int
	pendingCount  int
	domainCounts  map[string]int
	impactCounts  map[string]int
	kindCounts    map[string]int
}

// assembleKnowledgeGraph is a pure, zero-I/O builder that turns queried decision
// rows, edges, and cluster metadata into the complete KnowledgeGraphResponse.
func assembleKnowledgeGraph(in graphAssemblyInput) api.KnowledgeGraphResponse {
	stats := collectDecisionFacetStats(in.Decisions)

	nodes := make([]api.KnowledgeNode, 0, len(in.Decisions)*2)
	nodes = append(nodes, in.Decisions...)
	edges := make([]api.KnowledgeEdge, 0, len(in.Decisions)*3)

	clusters, clusterNodes, clusterEdges := buildClusterNodesAndEdges(in.Edges.cluster, stats.decisionIDs, in.ClusterMeta)
	nodes = append(nodes, clusterNodes...)
	edges = append(edges, clusterEdges...)

	tagNodes, tagEdges, tagCounts := buildFacetNodesAndEdges(in.Edges.tag, stats.decisionIDs, "tag:", "group_tag")
	nodes = append(nodes, tagNodes...)
	edges = append(edges, tagEdges...)

	compNodes, compEdges, compCounts := buildFacetNodesAndEdges(in.Edges.comp, stats.decisionIDs, "comp:", "component")
	nodes = append(nodes, compNodes...)
	edges = append(edges, compEdges...)

	for _, re := range in.Edges.rel {
		_, srcOK := stats.decisionIDs[re.Source]

		_, dstOK := stats.decisionIDs[re.Target]
		if srcOK && dstOK {
			edges = append(edges, re)
		}
	}

	normalizeEdgeTargetsAndDegrees(nodes, edges)

	total := len(in.Decisions)

	return api.KnowledgeGraphResponse{
		Summary: api.KnowledgeGraphSummary{
			Engine:            in.Engine,
			DuckPGQAvailable:  in.DuckPGQAvailable,
			DuckPGQError:      in.DuckPGQError,
			ScopeKind:         in.ScopeKind,
			ScopeID:           in.ScopeID,
			SourceFilter:      in.SourceFilter,
			PlanID:            in.PlanID,
			SpecID:            in.SpecID,
			MissionID:         in.MissionID,
			ScoutID:           in.ScoutID,
			TotalDecisions:    total,
			EnrichedDecisions: stats.enrichedCount,
			PendingDecisions:  stats.pendingCount,
			ClusterCount:      len(clusters),
			NodeCount:         len(nodes),
			EdgeCount:         len(edges),
			PropertyGraphName: decisionGraphName,
		},
		Clusters:     clusters,
		Nodes:        nodes,
		Edges:        edges,
		DomainCounts: mapToCountBuckets(stats.domainCounts, total),
		ImpactCounts: mapToCountBuckets(stats.impactCounts, total),
		KindCounts:   mapToCountBuckets(stats.kindCounts, total),
		TagCounts:    mapToCountBuckets(tagCounts, total),
		Components:   mapToCountBuckets(compCounts, total),
		SamplePGQ:    samplePGQQueries(),
	}
}

func collectDecisionFacetStats(decisions []api.KnowledgeNode) decisionFacetStats {
	stats := decisionFacetStats{
		decisionIDs:  make(map[string]struct{}, len(decisions)),
		domainCounts: make(map[string]int),
		impactCounts: make(map[string]int),
		kindCounts:   make(map[string]int),
	}

	for _, d := range decisions {
		stats.decisionIDs[d.ID] = struct{}{}

		if d.Enriched {
			stats.enrichedCount++
		}

		if d.Status != "confirmed" && d.Status != "delivered" {
			stats.pendingCount++
		}

		if d.Domain != "" {
			stats.domainCounts[d.Domain]++
		}

		if d.Impact != "" {
			stats.impactCounts[d.Impact]++
		}

		if d.DecisionKind != "" {
			stats.kindCounts[d.DecisionKind]++
		}
	}

	return stats
}

func buildClusterNodesAndEdges(
	rawEdges []api.KnowledgeEdge,
	decisionIDs map[string]struct{},
	clusterMeta map[string]clusterMeta,
) ([]api.KnowledgeCluster, []api.KnowledgeNode, []api.KnowledgeEdge) {
	clusterMembers := make(map[string][]string)
	seen := make(map[string]struct{})

	var (
		nodes []api.KnowledgeNode
		edges []api.KnowledgeEdge
	)

	for _, ce := range rawEdges {
		if _, ok := decisionIDs[ce.Source]; !ok {
			continue
		}

		cid := ce.Target
		clusterMembers[cid] = append(clusterMembers[cid], ce.Source)
		edges = append(edges, ce)

		if _, ok := seen[cid]; ok {
			continue
		}

		seen[cid] = struct{}{}
		meta := clusterMeta[cid]

		label := meta.Label
		if label == "" {
			label = cid
		}

		nodes = append(nodes, api.KnowledgeNode{
			ID:              "cluster:" + cid,
			Kind:            "cluster",
			Label:           label,
			SpecID:          meta.SpecID,
			ClusterID:       cid,
			ClusterLabel:    label,
			BusinessSummary: meta.Summary,
		})
	}

	clusters := make([]api.KnowledgeCluster, 0, len(clusterMembers))
	for cid, members := range clusterMembers {
		meta := clusterMeta[cid]

		label := meta.Label
		if label == "" {
			label = cid
		}

		clusters = append(clusters, api.KnowledgeCluster{
			ID:          cid,
			Label:       label,
			Summary:     meta.Summary,
			SpecID:      meta.SpecID,
			DecisionIDs: members,
			Count:       len(members),
		})
	}

	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].Count != clusters[j].Count {
			return clusters[i].Count > clusters[j].Count
		}

		return clusters[i].Label < clusters[j].Label
	})

	return clusters, nodes, edges
}

func buildFacetNodesAndEdges(
	rawEdges []api.KnowledgeEdge,
	decisionIDs map[string]struct{},
	idPrefix, nodeKind string,
) ([]api.KnowledgeNode, []api.KnowledgeEdge, map[string]int) {
	seen := make(map[string]struct{})
	counts := make(map[string]int)

	var (
		nodes []api.KnowledgeNode
		edges []api.KnowledgeEdge
	)

	for _, e := range rawEdges {
		if _, ok := decisionIDs[e.Source]; !ok {
			continue
		}

		counts[e.Target]++
		edges = append(edges, e)

		if _, ok := seen[e.Target]; ok {
			continue
		}

		seen[e.Target] = struct{}{}
		nodes = append(nodes, api.KnowledgeNode{
			ID:    idPrefix + e.Target,
			Kind:  nodeKind,
			Label: e.Target,
		})
	}

	return nodes, edges, counts
}

func normalizeEdgeTargetsAndDegrees(nodes []api.KnowledgeNode, edges []api.KnowledgeEdge) {
	deg := make(map[string]int, len(nodes))

	for i := range edges {
		switch edges[i].Relation {
		case "IN_CLUSTER":
			edges[i].Target = "cluster:" + edges[i].Target
		case "HAS_TAG":
			edges[i].Target = "tag:" + edges[i].Target
		case "AFFECTS":
			edges[i].Target = "comp:" + edges[i].Target
		}

		deg[edges[i].Source]++
		deg[edges[i].Target]++
	}

	for i := range nodes {
		nodes[i].Degree = deg[nodes[i].ID]
	}
}

func mapToCountBuckets(m map[string]int, total int) []api.DecisionCountItem {
	out := make([]api.DecisionCountItem, 0, len(m))
	for k, cnt := range m {
		share := 0.0
		if total > 0 {
			share = round1(float64(cnt) * 100 / float64(total))
		}

		out = append(out, api.DecisionCountItem{Key: k, Count: cnt, Share: share})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}

		return out[i].Key < out[j].Key
	})

	return out
}

func samplePGQQueries() []string {
	return []string{
		`SELECT d.question_id, d.spec_id, d.title, e.cluster_label, e.domain, e.impact FROM graph_decisions d JOIN decision_enrichments e ON e.question_id = d.question_id ORDER BY d.spec_id, e.cluster_label LIMIT 25`,
		`SELECT c.spec_id, c.label AS cluster, COUNT(*) AS decisions, c.summary FROM decision_clusters dc JOIN cluster_nodes c ON c.cluster_id = dc.cluster_id GROUP BY c.spec_id, c.label, c.summary ORDER BY decisions DESC LIMIT 20`,
		`SELECT a.title AS from_decision, r.relation, b.title AS to_decision, r.reason FROM decision_edges r JOIN graph_decisions a ON a.question_id = r.src_id JOIN graph_decisions b ON b.question_id = r.dst_id LIMIT 25`,
		`SELECT * FROM GRAPH_TABLE (decision_graph MATCH (d:Decision)-[:IN_CLUSTER]->(c:Cluster) COLUMNS (d.spec_id, d.title, c.label AS cluster)) LIMIT 25`,
		`SELECT * FROM GRAPH_TABLE (decision_graph MATCH (a:Decision)-[r:RELATES]->(b:Decision) COLUMNS (a.spec_id, a.title AS from_title, r.relation, b.title AS to_title)) LIMIT 25`,
	}
}
