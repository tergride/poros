package engine

import "slices"

// Explicit IDs take precedence over a group. Keep only the first position of a repeated ID.
type serverSelection struct {
	groupID string
	ranks   map[string]int
}

func selectServers(query ServersQuery) serverSelection {
	if len(query.IDs) == 0 {
		return serverSelection{groupID: query.GroupID}
	}
	ranks := make(map[string]int, len(query.IDs))
	for _, id := range query.IDs {
		if _, ok := ranks[id]; !ok {
			ranks[id] = len(ranks)
		}
	}
	return serverSelection{ranks: ranks}
}

func (s serverSelection) includes(groupID string) bool {
	return s.groupID == "" || s.groupID == groupID
}

// Listing and counter updates follow catalog order and can skip unrelated groups on disk.
func (s serverSelection) read(tx *profileTx, visit func(string, *serverRecord)) error {
	list, err := groups(tx)
	if err != nil {
		return err
	}
	for _, group := range list {
		if !s.includes(group.ID) {
			continue
		}
		var records []serverRecord
		if _, err := getJSON(tx, bucketServers, []byte(group.ID), &records); err != nil {
			return err
		}
		for i := range records {
			if _, ok := s.ranks[records[i].ID]; ok || s.ranks == nil {
				visit(group.ID, &records[i])
			}
		}
	}
	return nil
}

func (e *Engine) queryGroups(query ServersQuery) (map[string][]string, error) {
	selected := map[string][]string{}
	err := e.db.View(func(tx *profileTx) error {
		return selectServers(query).read(tx, func(groupID string, record *serverRecord) {
			selected[groupID] = append(selected[groupID], record.ID)
		})
	})
	return selected, err
}

// A target belongs to one catalog snapshot. Do not retain it across insertions or removals.
type serverTarget struct {
	group  *groupRecord
	record *serverRecord
}

// Measurement and address requests preserve explicit ID order, skipping missing servers.
func (s *serverStore) targets(query ServersQuery) []serverTarget {
	selection := selectServers(query)
	targets := make([]serverTarget, len(selection.ranks))
	for i := range s.groups {
		group := &s.groups[i]
		if !selection.includes(group.ID) {
			continue
		}
		records := s.servers[group.ID]
		for j := range records {
			target := serverTarget{group, &records[j]}
			if selection.ranks == nil {
				targets = append(targets, target)
			} else if rank, ok := selection.ranks[target.record.ID]; ok {
				targets[rank] = target
				delete(selection.ranks, target.record.ID)
			}
		}
	}
	if len(selection.ranks) != 0 {
		targets = slices.DeleteFunc(targets, func(t serverTarget) bool { return t.record == nil })
	}
	return targets
}
