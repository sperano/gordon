package renovate

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// imagesAsLinks turns every Markdown image of the release notes into a
// link to it: an upstream changelog's image would otherwise load in the
// owner's browser (a tracking pixel) when the task is opened. An image
// already inside a link (a badge, [![alt](img)](href)) becomes its text
// instead, and a link inside an image's alt text becomes its text: a link
// nested in a link is invalid HTML and breaks the outer one.
type imagesAsLinks struct{}

func (imagesAsLinks) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	var images []*ast.Image
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && entering {
			images = append(images, img)
		}
		return ast.WalkContinue, nil
	})
	for _, img := range images {
		parent := img.Parent()
		unwrapLinks(img, source)
		if inLink(img) {
			for _, c := range imageText(img) {
				parent.InsertBefore(parent, img, c)
			}
			parent.RemoveChild(parent, img)
			continue
		}
		link := ast.NewLink()
		link.Destination, link.Title = img.Destination, img.Title
		for _, c := range imageText(img) {
			link.AppendChild(link, c)
		}
		parent.ReplaceChild(parent, img, link)
	}
}

// imageText detaches and returns the image's alt text nodes, or a text
// node holding its URL when it has no alt text.
func imageText(img *ast.Image) []ast.Node {
	var nodes []ast.Node
	for c := img.FirstChild(); c != nil; c = img.FirstChild() {
		img.RemoveChild(img, c)
		nodes = append(nodes, c)
	}
	if len(nodes) == 0 {
		nodes = append(nodes, ast.NewString(img.Destination))
	}
	return nodes
}

// inLink reports whether n sits inside a link.
func inLink(n ast.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if _, ok := p.(*ast.Link); ok {
			return true
		}
	}
	return false
}

// unwrapLinks replaces every link and autolink under n with its text.
func unwrapLinks(n ast.Node, source []byte) {
	for c := n.FirstChild(); c != nil; {
		next := c.NextSibling()
		switch l := c.(type) {
		case *ast.Link:
			unwrapLinks(l, source)
			for gc := l.FirstChild(); gc != nil; gc = l.FirstChild() {
				l.RemoveChild(l, gc)
				n.InsertBefore(n, l, gc)
			}
			n.RemoveChild(n, l)
		case *ast.AutoLink:
			n.ReplaceChild(n, l, ast.NewString(l.Label(source)))
		default:
			unwrapLinks(c, source)
		}
		c = next
	}
}
