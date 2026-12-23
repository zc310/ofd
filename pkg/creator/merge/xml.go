package merge

import (
	"github.com/zc310/ofd/internal/xmlcodec"
)

func marshalOFDXML(doc *xmlcodec.Document) ([]byte, error) {
	if root := doc.Root(); root != nil {
		prefixOFDXML(root)
	}
	return xmlcodec.MarshalDocument(doc)
}
