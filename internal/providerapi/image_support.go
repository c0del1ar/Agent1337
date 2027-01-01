package providerapi

import (
	"encoding/json"
	"slices"
	"strings"
)

// ImageSupport is empty when the provider did not advertise a usable capability.
type ImageSupport string

const (
	ImageSupported   ImageSupport = "supported"
	ImageUnsupported ImageSupport = "unsupported"
)

// ModelImageSupport reads optional metadata without changing model discovery
// when a provider omits it or supplies an unrecognized shape.
func ModelImageSupport(models []ModelInfo, model string) ImageSupport {
	if model == "" {
		return ""
	}
	var result ImageSupport
	for _, entry := range models {
		if strings.TrimSpace(entry.ID) != model {
			continue
		}
		support, conflict := advertisedImageSupport(entry)
		if conflict || (result != "" && support != "" && support != result) {
			return ""
		}
		if support != "" {
			result = support
		}
	}
	return result
}

func advertisedImageSupport(model ModelInfo) (ImageSupport, bool) {
	var capabilities struct {
		ImageInput struct {
			Supported *bool `json:"supported"`
		} `json:"image_input"`
	}
	var architecture struct {
		InputModalities []string `json:"input_modalities"`
	}
	hasCapability := json.Unmarshal(model.Capabilities, &capabilities) == nil &&
		capabilities.ImageInput.Supported != nil
	hasModalities := json.Unmarshal(model.Architecture, &architecture) == nil &&
		len(architecture.InputModalities) > 0
	if !hasCapability && !hasModalities {
		return "", false
	}
	supportedByModalities := slices.Contains(architecture.InputModalities, "image")
	if hasCapability && hasModalities && *capabilities.ImageInput.Supported != supportedByModalities {
		return "", true
	}
	if hasCapability && *capabilities.ImageInput.Supported || hasModalities && supportedByModalities {
		return ImageSupported, false
	}
	return ImageUnsupported, false
}
