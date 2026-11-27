package config

import "testing"

func TestBlockRewardHalves(t *testing.T) {
	tests := []struct {
		height int64
		want   int64
	}{
		{0, 0},
		{1, 50},
		{10_000, 50},
		{10_001, 25},
		{20_001, 12},
		{30_001, 6},
		{40_001, 3},
		{50_001, 1},
		{60_001, 0},
	}

	for _, test := range tests {
		if got := BlockReward(test.height, DefaultMiningReward); got != test.want {
			t.Fatalf("BlockReward(%d) = %d, want %d", test.height, got, test.want)
		}
	}
}

func TestTotalMinedSupplyIsCapped(t *testing.T) {
	total := int64(0)

	for height := int64(1); height <= 60_000; height++ {
		total += BlockReward(height, DefaultMiningReward)
	}

	if total != 970_000 {
		t.Fatalf("total supply = %d, want 970,000", total)
	}
}
