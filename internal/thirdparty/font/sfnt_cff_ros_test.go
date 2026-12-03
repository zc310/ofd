package font

import (
	"reflect"
	"testing"
)

// Adobe 5176 §18 requires ROS to be the first Top DICT operator in a CIDFont.
// Browser font sanitizers reject CID fonts with metadata preceding ROS.
func TestCIDCFFTopDICTWritesROSBeforeMetadata(t *testing.T) {
	top := &cffTopDICT{
		IsCID: true, ROS1: "Adobe", ROS2: "Identity", ROS3: 0,
		Version: "1.0", Notice: "OFD regression", Copyright: "OFD copyright",
		FullName: "OFD Regular", FamilyName: "OFD", Weight: "Regular",
		CharstringType: 2, FontMatrix: [6]float64{0.001, 0, 0, 0.001, 0, 0},
		UnderlinePosition: -100, UnderlineThickness: 50, CIDCount: 65535,
	}
	strings := &cffINDEX{}
	data, err := top.Write(strings)
	if err != nil {
		t.Fatal(err)
	}
	var operators []int
	if err := parseDICT(data, false, func(op int, _ []int, _ []float64) bool {
		operators = append(operators, op)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(operators) == 0 || operators[0] != 256+30 {
		t.Fatalf("first Top DICT operator = %v, want ROS (286)", operators)
	}
	reparsed, err := parseTopDICT(data, strings)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reparsed, top) {
		t.Fatalf("Top DICT metadata changed: got %+v, want %+v", reparsed, top)
	}
}
