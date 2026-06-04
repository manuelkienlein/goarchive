// Package inventorycompare compares two file-inventory snapshots without
// touching the inventoried files.
package inventorycompare

import "sort"

type ChangeType string

const (
	ChangeAdded                  ChangeType = "added"
	ChangeRemoved                ChangeType = "removed"
	ChangeModified               ChangeType = "modified"
	ChangeMoved                  ChangeType = "moved"
	ChangeDuplicateCreated       ChangeType = "duplicate_created"
	ChangeDuplicateRemoved       ChangeType = "duplicate_removed"
	ChangeDuplicateCopiesAdded   ChangeType = "duplicate_copies_added"
	ChangeDuplicateCopiesRemoved ChangeType = "duplicate_copies_removed"
)

var ChangeTypes = []ChangeType{
	ChangeAdded,
	ChangeRemoved,
	ChangeModified,
	ChangeMoved,
	ChangeDuplicateCreated,
	ChangeDuplicateRemoved,
	ChangeDuplicateCopiesAdded,
	ChangeDuplicateCopiesRemoved,
}

type Record struct {
	Path     string
	Checksum string
	Size     int64
}

type Difference struct {
	Change             ChangeType
	OldPath            string
	NewPath            string
	Checksum           string
	OldChecksum        string
	NewChecksum        string
	OldSize            int64
	NewSize            int64
	OldDuplicateCopies int
	NewDuplicateCopies int
}

type Result struct {
	Differences []Difference
	Counts      map[ChangeType]int
}

func Compare(oldRecords, newRecords []Record) Result {
	oldByPath := recordsByPath(oldRecords)
	newByPath := recordsByPath(newRecords)
	oldCopies := copiesByChecksum(oldRecords)
	newCopies := copiesByChecksum(newRecords)

	var added, removed, modified, moved, duplicateChanges []Difference
	unmatchedOld := make(map[string][]Record)
	unmatchedNew := make(map[string][]Record)

	for _, oldRecord := range sortedRecords(oldRecords) {
		newRecord, exists := newByPath[oldRecord.Path]
		if !exists {
			unmatchedOld[oldRecord.Checksum] = append(unmatchedOld[oldRecord.Checksum], oldRecord)
			continue
		}
		if oldRecord.Checksum == newRecord.Checksum {
			continue
		}
		modified = append(modified, Difference{
			Change: ChangeModified, OldPath: oldRecord.Path, NewPath: newRecord.Path,
			OldChecksum: oldRecord.Checksum, NewChecksum: newRecord.Checksum,
			OldSize: oldRecord.Size, NewSize: newRecord.Size,
			OldDuplicateCopies: oldCopies[oldRecord.Checksum],
			NewDuplicateCopies: newCopies[newRecord.Checksum],
		})
	}
	for _, newRecord := range sortedRecords(newRecords) {
		if _, exists := oldByPath[newRecord.Path]; !exists {
			unmatchedNew[newRecord.Checksum] = append(unmatchedNew[newRecord.Checksum], newRecord)
		}
	}

	for _, checksum := range sortedChecksumUnion(unmatchedOld, unmatchedNew) {
		oldGroup := sortedRecords(unmatchedOld[checksum])
		newGroup := sortedRecords(unmatchedNew[checksum])
		pairs := 0
		if checksum != "" {
			pairs = min(len(oldGroup), len(newGroup))
		}
		for index := 0; index < pairs; index++ {
			moved = append(moved, Difference{
				Change: ChangeMoved, OldPath: oldGroup[index].Path, NewPath: newGroup[index].Path,
				Checksum: checksum, OldSize: oldGroup[index].Size, NewSize: newGroup[index].Size,
				OldDuplicateCopies: oldCopies[checksum], NewDuplicateCopies: newCopies[checksum],
			})
		}
		for _, oldRecord := range oldGroup[pairs:] {
			removed = append(removed, Difference{
				Change: ChangeRemoved, OldPath: oldRecord.Path, Checksum: oldRecord.Checksum,
				OldSize: oldRecord.Size, OldDuplicateCopies: oldCopies[oldRecord.Checksum],
				NewDuplicateCopies: newCopies[oldRecord.Checksum],
			})
		}
		for _, newRecord := range newGroup[pairs:] {
			added = append(added, Difference{
				Change: ChangeAdded, NewPath: newRecord.Path, Checksum: newRecord.Checksum,
				NewSize: newRecord.Size, OldDuplicateCopies: oldCopies[newRecord.Checksum],
				NewDuplicateCopies: newCopies[newRecord.Checksum],
			})
		}
	}

	for _, checksum := range sortedCountChecksumUnion(oldCopies, newCopies) {
		change := duplicateChange(oldCopies[checksum], newCopies[checksum])
		if change == "" {
			continue
		}
		duplicateChanges = append(duplicateChanges, Difference{
			Change: change, Checksum: checksum,
			OldDuplicateCopies: oldCopies[checksum], NewDuplicateCopies: newCopies[checksum],
		})
	}

	for _, differences := range [][]Difference{added, removed, modified, moved, duplicateChanges} {
		sortDifferences(differences)
	}
	result := Result{Counts: make(map[ChangeType]int)}
	result.Differences = append(result.Differences, added...)
	result.Differences = append(result.Differences, removed...)
	result.Differences = append(result.Differences, modified...)
	result.Differences = append(result.Differences, moved...)
	result.Differences = append(result.Differences, duplicateChanges...)
	for _, difference := range result.Differences {
		result.Counts[difference.Change]++
	}
	return result
}

func duplicateChange(oldCopies, newCopies int) ChangeType {
	switch {
	case oldCopies < 2 && newCopies >= 2:
		return ChangeDuplicateCreated
	case oldCopies >= 2 && newCopies < 2:
		return ChangeDuplicateRemoved
	case oldCopies >= 2 && newCopies > oldCopies:
		return ChangeDuplicateCopiesAdded
	case oldCopies >= 2 && newCopies >= 2 && newCopies < oldCopies:
		return ChangeDuplicateCopiesRemoved
	default:
		return ""
	}
}

func recordsByPath(records []Record) map[string]Record {
	result := make(map[string]Record, len(records))
	for _, record := range records {
		result[record.Path] = record
	}
	return result
}

func copiesByChecksum(records []Record) map[string]int {
	result := make(map[string]int)
	for _, record := range records {
		if record.Checksum != "" {
			result[record.Checksum]++
		}
	}
	return result
}

func sortedRecords(records []Record) []Record {
	result := append([]Record(nil), records...)
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

func sortedChecksumUnion(left, right map[string][]Record) []string {
	values := make(map[string]struct{}, len(left)+len(right))
	for checksum := range left {
		values[checksum] = struct{}{}
	}
	for checksum := range right {
		values[checksum] = struct{}{}
	}
	return sortedKeys(values)
}

func sortedCountChecksumUnion(left, right map[string]int) []string {
	values := make(map[string]struct{}, len(left)+len(right))
	for checksum := range left {
		values[checksum] = struct{}{}
	}
	for checksum := range right {
		values[checksum] = struct{}{}
	}
	return sortedKeys(values)
}

func sortedKeys(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sortDifferences(differences []Difference) {
	sort.Slice(differences, func(i, j int) bool {
		left := differences[i].OldPath + "\x00" + differences[i].NewPath + "\x00" + differences[i].Checksum
		right := differences[j].OldPath + "\x00" + differences[j].NewPath + "\x00" + differences[j].Checksum
		return left < right
	})
}
