package services

import (
	"math/rand"
	"strings"
	"time"
)

var (
	styles = []string{
		"cinematic, 8k resolution, photorealistic",
		"highly detailed, digital art, rendering",
		"anime style, vibrant colors, detailed line art",
		"vintage film, dramatic shadows, warm tones",
		"cyberpunk aesthetic, neon lighting, dark synthwave vibes",
	}

	lightings = []string{
		"volumetric lighting, golden hour",
		"neon glow, high contrast shadows",
		"soft ambient light, diffused glow",
		"cinematic studio lighting, moody atmosphere",
		"backlit silhouette, dramatic sunrays",
	}

	cameras = []string{
		"slow panning shot, shallow depth of field",
		"dynamic drone shot, wide-angle lens",
		"close-up detail tracking shot",
		"steadycam follow shot, 35mm lens",
		"fixed static angle, cinematic composition",
	}
)

type PromptOptimizer struct {
	rand *rand.Rand
}

func NewPromptOptimizer() *PromptOptimizer {
	return &PromptOptimizer{
		rand: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// Optimize expands a short user prompt with randomized high-quality cinematic descriptors.
func (o *PromptOptimizer) Optimize(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ""
	}

	// Pick random enhancements
	style := styles[o.rand.Intn(len(styles))]
	lighting := lightings[o.rand.Intn(len(lightings))]
	camera := cameras[o.rand.Intn(len(cameras))]

	// Construct optimized prompt
	return prompt + ", " + style + ", " + lighting + ", " + camera
}
