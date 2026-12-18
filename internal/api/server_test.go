package api

import (
	"reflect"
	"strings"
	"testing"
)

func TestMoveOrderBetweenColumnsAppendsByDefault(t *testing.T) {
	source := []int64{1, 2, 3}
	destination := []int64{4, 5}

	gotSource, gotDestination, position := moveOrder(source, destination, 2, false, nil)

	if !reflect.DeepEqual(gotSource, []int64{1, 3}) {
		t.Errorf("source order = %v, want [1 3]", gotSource)
	}
	if !reflect.DeepEqual(gotDestination, []int64{4, 5, 2}) {
		t.Errorf("destination order = %v, want [4 5 2]", gotDestination)
	}
	if position != 2 {
		t.Errorf("position = %d, want 2", position)
	}
}

func TestMoveOrderInsertsAtRequestedPositionInSameColumn(t *testing.T) {
	column := []int64{1, 2, 3, 4}
	requested := 1

	gotSource, gotColumn, position := moveOrder(nil, column, 3, true, &requested)

	if gotSource != nil {
		t.Errorf("source order = %v, want nil", gotSource)
	}
	if !reflect.DeepEqual(gotColumn, []int64{1, 3, 2, 4}) {
		t.Errorf("column order = %v, want [1 3 2 4]", gotColumn)
	}
	if position != requested {
		t.Errorf("position = %d, want %d", position, requested)
	}
}

func TestMoveOrderClampsPositionToEnd(t *testing.T) {
	destination := []int64{4, 5}
	requested := 99

	_, gotDestination, position := moveOrder([]int64{1}, destination, 1, false, &requested)

	if !reflect.DeepEqual(gotDestination, []int64{4, 5, 1}) {
		t.Errorf("destination order = %v, want [4 5 1]", gotDestination)
	}
	if position != 2 {
		t.Errorf("position = %d, want 2", position)
	}
}

func TestValidPassword(t *testing.T) {
	for _, password := range []string{"12345678", string(make([]byte, 72))} {
		if !validPassword(password) {
			t.Errorf("validPassword(%d bytes) = false, want true", len(password))
		}
	}
	for _, password := range []string{"short", string(make([]byte, 73))} {
		if validPassword(password) {
			t.Errorf("validPassword(%d bytes) = true, want false", len(password))
		}
	}
}

func TestNewColumnIDGeneratesUniqueIDs(t *testing.T) {
	first, err := newColumnID()
	if err != nil {
		t.Fatalf("newColumnID() error = %v", err)
	}
	second, err := newColumnID()
	if err != nil {
		t.Fatalf("newColumnID() second call error = %v", err)
	}
	if !strings.HasPrefix(first, "col_") || len(first) != len("col_")+24 {
		t.Errorf("generated column ID %q has unexpected format", first)
	}
	if first == second {
		t.Errorf("generated IDs are equal: %q", first)
	}
}
