package channel

import (
	"testing"

	"github.com/maas-platform/backend/internal/model"
)

type fakeChannelRepo struct {
	channels []model.Channel
}

func (f *fakeChannelRepo) GetChannelsByModel(modelName string) ([]model.Channel, error) {
	return f.channels, nil
}

func TestPickChannelSingle(t *testing.T) {
	repo := &fakeChannelRepo{channels: []model.Channel{{ID: 1, Name: "a", Weight: 1}}}
	r := NewRouter(repo)
	ch, err := r.PickChannel("gpt-4o")
	if err != nil || ch.ID != 1 {
		t.Fatalf("pick = %v, %v", ch, err)
	}
}

func TestPickChannelNoChannel(t *testing.T) {
	r := NewRouter(&fakeChannelRepo{})
	if _, err := r.PickChannel("unknown"); err == nil {
		t.Fatal("expected ErrNoAvailableChannel")
	}
}

func TestPickChannelExclude(t *testing.T) {
	repo := &fakeChannelRepo{channels: []model.Channel{{ID: 1, Weight: 1}, {ID: 2, Weight: 1}}}
	r := NewRouter(repo)
	ch, err := r.PickChannel("gpt-4o", 1)
	if err != nil || ch.ID != 2 {
		t.Fatalf("pick = %v, %v", ch, err)
	}
	if _, err := r.PickChannel("gpt-4o", 1, 2); err == nil {
		t.Fatal("all excluded should error")
	}
}

func TestPickChannelWeightedRotation(t *testing.T) {
	// 权重 1:3，10 次选择中渠道2应明显更多
	repo := &fakeChannelRepo{channels: []model.Channel{{ID: 1, Weight: 1}, {ID: 2, Weight: 3}}}
	r := NewRouter(repo)

	counts := map[uint]int{}
	for i := 0; i < 40; i++ {
		ch, err := r.PickChannel("gpt-4o")
		if err != nil {
			t.Fatal(err)
		}
		counts[ch.ID]++
	}
	if counts[2] <= counts[1] {
		t.Fatalf("weighted rotation wrong: %v", counts)
	}
	if counts[1]+counts[2] != 40 {
		t.Fatalf("unexpected counts: %v", counts)
	}
}

func TestTestChannelConnectionUnimplemented(t *testing.T) {
	err := TestChannelConnection(&model.Channel{Type: model.ChannelTypeBedrock})
	if err == nil {
		t.Fatal("bedrock should return unsupported error")
	}
}
