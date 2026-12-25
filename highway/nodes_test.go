package highway

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestUploadNodeHistoryOrdersOnlyCurrentCandidates(t *testing.T) {
	a := Server{Host: "192.0.2.1", Port: 14000}
	b := Server{Host: "192.0.2.1", Port: 80}
	c := Server{Host: "192.0.2.2", Port: 80}
	history := NewUploadNodeHistory()
	history.Record(1004, a, false)
	history.Record(1004, b, true)
	original := []Server{a, c, b, a}
	if got, want := history.Order(1004, original), []Server{b, c, a}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ordered = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(original, []Server{a, c, b, a}) {
		t.Fatalf("Order mutated candidates: %v", original)
	}
	if got := history.Order(1003, []Server{a, c, b}); !reflect.DeepEqual(got, []Server{a, c, b}) {
		t.Fatalf("upload type leaked observations: %v", got)
	}
	if got := history.Order(1004, []Server{c}); !reflect.DeepEqual(got, []Server{c}) {
		t.Fatalf("history introduced or removed current candidates: %v", got)
	}
}

func TestUploadNodeHistoryTTLAndRecovery(t *testing.T) {
	a := Server{Host: "192.0.2.1", Port: 14000}
	b := Server{Host: "192.0.2.1", Port: 80}
	c := Server{Host: "192.0.2.2", Port: 80}
	current := time.Unix(1000, 0)
	history := NewUploadNodeHistory()
	history.now = func() time.Time { return current }
	history.Record(1004, a, false)
	history.Record(1004, b, false)
	if got := history.Order(1004, []Server{a, b}); !reflect.DeepEqual(got, []Server{a, b}) {
		t.Fatalf("all failed candidates must remain eligible: %v", got)
	}
	if got := history.Order(1004, []Server{a, c}); !reflect.DeepEqual(got, []Server{c, a}) {
		t.Fatalf("unknown was not preferred over failure: %v", got)
	}
	current = current.Add(NodeFailureTTL)
	if got := history.Order(1004, []Server{a, c}); !reflect.DeepEqual(got, []Server{a, c}) {
		t.Fatalf("failure did not expire: %v", got)
	}
	history.Record(1004, b, true)
	if got := history.Order(1004, []Server{a, b}); !reflect.DeepEqual(got, []Server{b, a}) {
		t.Fatalf("success was not preferred: %v", got)
	}
	current = current.Add(NodeSuccessTTL)
	if got := history.Order(1004, []Server{a, b}); !reflect.DeepEqual(got, []Server{a, b}) {
		t.Fatalf("success did not expire: %v", got)
	}

	history.Record(1004, b, true)
	history.Record(1004, b, false)
	if got := history.Order(1004, []Server{b, a}); !reflect.DeepEqual(got, []Server{a, b}) {
		t.Fatalf("new failure did not replace success: %v", got)
	}
	history.Record(1004, b, true)
	if got := history.Order(1004, []Server{a, b}); !reflect.DeepEqual(got, []Server{b, a}) {
		t.Fatalf("new success did not replace failure: %v", got)
	}
}

func TestUploadNodeHistoryCapsObservations(t *testing.T) {
	a := Server{Host: "192.0.2.1", Port: 14000}
	c := Server{Host: "192.0.2.2", Port: 80}
	history := NewUploadNodeHistory()
	history.Record(1004, a, false)
	for port := 10000; port < 10200; port++ {
		history.Record(1004, Server{Host: "192.0.2.3", Port: port}, false)
	}
	if got := history.Len(); got != MaxNodeObservations {
		t.Fatalf("observations = %d, want cap %d", got, MaxNodeObservations)
	}
	if got := history.Order(1004, []Server{a, c}); !reflect.DeepEqual(got, []Server{a, c}) {
		t.Fatalf("oldest observation was not evicted: %v", got)
	}
	for i := 0; i < MaxNodeObservations*2; i++ {
		history.Record(1004, Server{Host: fmt.Sprintf("198.51.100.%d", i+1), Port: 80}, true)
		if got := history.Len(); got > MaxNodeObservations {
			t.Fatalf("observations exceeded cap: %d", got)
		}
	}
}
