package dispatch

import "encoding/json"

// Keys of a container's resources object and of the resources a label
// selects.
const (
	requestsKey = "requests"
	limitsKey   = "limits"
	cpuKey      = "cpu"
	memoryKey   = "memory"
)

// resourceList is one section of a container's resources (requests or
// limits): resource name to its raw quantity.
type resourceList map[string]json.RawMessage

// decodeResources reads a composed resources object; nil is an empty one.
func decodeResources(raw json.RawMessage) (map[string]json.RawMessage, error) {
	resources := map[string]json.RawMessage{}
	if raw != nil {
		if err := json.Unmarshal(raw, &resources); err != nil || resources == nil {
			return nil, refuse(CodePod, "resources: want an object")
		}
	}
	return resources, nil
}

// section reads resources[key], requests or limits; a missing one is empty.
func section(resources map[string]json.RawMessage, key string) (resourceList, error) {
	list := resourceList{}
	if raw, ok := resources[key]; ok {
		if err := json.Unmarshal(raw, &list); err != nil || list == nil {
			return nil, refuse(CodePod, "resources.%s: want an object", key)
		}
	}
	return list, nil
}

// quantity is the composed string quantity of name in list, and whether
// list has one.
func (l resourceList) quantity(key, name string) (string, bool, error) {
	raw, ok := l[name]
	if !ok {
		return "", false, nil
	}
	var q string
	if err := json.Unmarshal(raw, &q); err != nil {
		return "", false, refuse(CodePod, "resources.%s.%s: want a string", key, name)
	}
	return q, true, nil
}

// set writes the string quantity q as name.
func (l resourceList) set(name, q string) {
	l[name], _ = json.Marshal(q)
}

// encodeResources writes the sections back into resources and encodes it.
func encodeResources(resources map[string]json.RawMessage, sections map[string]resourceList) (json.RawMessage, error) {
	for key, list := range sections {
		encoded, err := json.Marshal(list)
		if err != nil {
			return nil, refuse(CodePod, "resources.%s: %v", key, err)
		}
		resources[key] = encoded
	}
	encoded, err := json.Marshal(resources)
	if err != nil {
		return nil, refuse(CodePod, "resources: %v", err)
	}
	return encoded, nil
}
