package event

import (
	"crypto/sha256"
	"encoding/hex"
)

// BodyDigestBytes is how much of a body's SHA-256 names the delivery of
// a source the receiver does not parse (BodyDeliveryKey).
const BodyDigestBytes = 16

// BodyDeliveryKey is the delivery key of an unparsed source's body
// (wiki-comment, image-build): "<source>/body/<first BodyDigestBytes of
// SHA-256(body), in hex>", so a redelivery of the same body is a
// duplicate.
func BodyDeliveryKey(source Source, body []byte) string {
	sum := sha256.Sum256(body)
	return string(source) + "/body/" + hex.EncodeToString(sum[:BodyDigestBytes])
}

// AskImageBuildHeader marks the inbox row of an image-build request an
// ask Session sent through Gordon's MCP server (submit_image_build) for
// the asked project's own image; its value is the asked task's Gordon
// id, which the ask's build limit counts by. It is the only image-build
// row the worker role inserts: a signed request is the receiver's, and
// the receiver stores no header of this name.
const AskImageBuildHeader = "X-Gordon-Ask-Image-Build"
