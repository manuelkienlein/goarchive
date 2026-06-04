package inventorycompare

import "testing"

func TestCompareClassifiesFileAndDuplicateChanges(t *testing.T) {
	oldRecords := []Record{
		{Path: "/same.txt", Checksum: "same", Size: 10},
		{Path: "/modified.txt", Checksum: "old-content", Size: 20},
		{Path: "/removed.txt", Checksum: "removed", Size: 30},
		{Path: "/old/location.txt", Checksum: "moved", Size: 40},
		{Path: "/duplicates/a.txt", Checksum: "resolved-duplicate", Size: 50},
		{Path: "/duplicates/b.txt", Checksum: "resolved-duplicate", Size: 50},
	}
	newRecords := []Record{
		{Path: "/same.txt", Checksum: "same", Size: 10},
		{Path: "/modified.txt", Checksum: "new-content", Size: 21},
		{Path: "/added.txt", Checksum: "added", Size: 31},
		{Path: "/new/location.txt", Checksum: "moved", Size: 40},
		{Path: "/duplicates/a.txt", Checksum: "resolved-duplicate", Size: 50},
		{Path: "/new-duplicates/a.txt", Checksum: "new-duplicate", Size: 60},
		{Path: "/new-duplicates/b.txt", Checksum: "new-duplicate", Size: 60},
	}

	result := Compare(oldRecords, newRecords)
	wantCounts := map[ChangeType]int{
		ChangeAdded:            3,
		ChangeRemoved:          2,
		ChangeModified:         1,
		ChangeMoved:            1,
		ChangeDuplicateCreated: 1,
		ChangeDuplicateRemoved: 1,
	}
	for change, want := range wantCounts {
		if got := result.Counts[change]; got != want {
			t.Errorf("count[%s] = %d, want %d; differences = %#v", change, got, want, result.Differences)
		}
	}
	if len(result.Differences) != 9 {
		t.Fatalf("differences = %d, want 9: %#v", len(result.Differences), result.Differences)
	}

	var moved Difference
	for _, difference := range result.Differences {
		if difference.Change == ChangeMoved {
			moved = difference
		}
	}
	if moved.OldPath != "/old/location.txt" || moved.NewPath != "/new/location.txt" || moved.Checksum != "moved" {
		t.Errorf("moved difference = %#v", moved)
	}
}

func TestComparePairsDuplicateMovesDeterministically(t *testing.T) {
	result := Compare(
		[]Record{{Path: "/old/b", Checksum: "same"}, {Path: "/old/a", Checksum: "same"}},
		[]Record{{Path: "/new/d", Checksum: "same"}, {Path: "/new/c", Checksum: "same"}},
	)
	if result.Counts[ChangeMoved] != 2 {
		t.Fatalf("moved = %d; differences = %#v", result.Counts[ChangeMoved], result.Differences)
	}
	if result.Differences[0].OldPath != "/old/a" || result.Differences[0].NewPath != "/new/c" {
		t.Errorf("first move = %#v", result.Differences[0])
	}
}

func TestCompareReportsDuplicateCopyCountChanges(t *testing.T) {
	oldRecords := []Record{
		{Path: "/a", Checksum: "growing"}, {Path: "/b", Checksum: "growing"},
		{Path: "/c", Checksum: "shrinking"}, {Path: "/d", Checksum: "shrinking"}, {Path: "/e", Checksum: "shrinking"},
	}
	newRecords := []Record{
		{Path: "/a", Checksum: "growing"}, {Path: "/b", Checksum: "growing"}, {Path: "/f", Checksum: "growing"},
		{Path: "/c", Checksum: "shrinking"}, {Path: "/d", Checksum: "shrinking"},
	}
	result := Compare(oldRecords, newRecords)
	if result.Counts[ChangeDuplicateCopiesAdded] != 1 || result.Counts[ChangeDuplicateCopiesRemoved] != 1 {
		t.Errorf("counts = %#v", result.Counts)
	}
}
