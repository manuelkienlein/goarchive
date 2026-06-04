package inspection

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"strings"
)

type ooxmlContentType struct {
	format    string
	mediaType string
	mainPart  string
}

var ooxmlContentTypes = map[string]ooxmlContentType{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml": {
		format:    "docx",
		mediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		mainPart:  "/word/document.xml",
	},
	"application/vnd.ms-word.document.macroenabled.main+xml": {
		format:    "docm",
		mediaType: "application/vnd.ms-word.document.macroEnabled.12",
		mainPart:  "/word/document.xml",
	},
	"application/vnd.openxmlformats-officedocument.wordprocessingml.template.main+xml": {
		format:    "dotx",
		mediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.template",
		mainPart:  "/word/document.xml",
	},
	"application/vnd.ms-word.template.macroenabledtemplate.main+xml": {
		format:    "dotm",
		mediaType: "application/vnd.ms-word.template.macroEnabled.12",
		mainPart:  "/word/document.xml",
	},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml": {
		format:    "xlsx",
		mediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		mainPart:  "/xl/workbook.xml",
	},
	"application/vnd.ms-excel.sheet.macroenabled.main+xml": {
		format:    "xlsm",
		mediaType: "application/vnd.ms-excel.sheet.macroEnabled.12",
		mainPart:  "/xl/workbook.xml",
	},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.template.main+xml": {
		format:    "xltx",
		mediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.template",
		mainPart:  "/xl/workbook.xml",
	},
	"application/vnd.ms-excel.template.macroenabled.main+xml": {
		format:    "xltm",
		mediaType: "application/vnd.ms-excel.template.macroEnabled.12",
		mainPart:  "/xl/workbook.xml",
	},
	"application/vnd.ms-excel.sheet.binary.macroenabled.main": {
		format:    "xlsb",
		mediaType: "application/vnd.ms-excel.sheet.binary.macroEnabled.12",
		mainPart:  "/xl/workbook.bin",
	},
	"application/vnd.ms-excel.addin.macroenabled.main+xml": {
		format:    "xlam",
		mediaType: "application/vnd.ms-excel.addin.macroEnabled.12",
		mainPart:  "/xl/workbook.xml",
	},
	"application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml": {
		format:    "pptx",
		mediaType: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.ms-powerpoint.presentation.macroenabled.main+xml": {
		format:    "pptm",
		mediaType: "application/vnd.ms-powerpoint.presentation.macroEnabled.12",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.openxmlformats-officedocument.presentationml.template.main+xml": {
		format:    "potx",
		mediaType: "application/vnd.openxmlformats-officedocument.presentationml.template",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.ms-powerpoint.template.macroenabled.main+xml": {
		format:    "potm",
		mediaType: "application/vnd.ms-powerpoint.template.macroEnabled.12",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.openxmlformats-officedocument.presentationml.slideshow.main+xml": {
		format:    "ppsx",
		mediaType: "application/vnd.openxmlformats-officedocument.presentationml.slideshow",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.ms-powerpoint.slideshow.macroenabled.main+xml": {
		format:    "ppsm",
		mediaType: "application/vnd.ms-powerpoint.slideshow.macroEnabled.12",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.ms-powerpoint.addin.macroenabled.main+xml": {
		format:    "ppam",
		mediaType: "application/vnd.ms-powerpoint.addin.macroEnabled.12",
		mainPart:  "/ppt/presentation.xml",
	},
	"application/vnd.ms-visio.drawing.main+xml": {
		format:    "vsdx",
		mediaType: "application/vnd.ms-visio.drawing",
		mainPart:  "/visio/document.xml",
	},
	"application/vnd.ms-visio.drawing.macroenabled.main+xml": {
		format:    "vsdm",
		mediaType: "application/vnd.ms-visio.drawing.macroEnabled.12",
		mainPart:  "/visio/document.xml",
	},
	"application/vnd.ms-visio.stencil.main+xml": {
		format:    "vssx",
		mediaType: "application/vnd.ms-visio.stencil",
		mainPart:  "/visio/document.xml",
	},
	"application/vnd.ms-visio.stencil.macroenabled.main+xml": {
		format:    "vssm",
		mediaType: "application/vnd.ms-visio.stencil.macroEnabled.12",
		mainPart:  "/visio/document.xml",
	},
	"application/vnd.ms-visio.template.main+xml": {
		format:    "vstx",
		mediaType: "application/vnd.ms-visio.template",
		mainPart:  "/visio/document.xml",
	},
	"application/vnd.ms-visio.template.macroenabled.main+xml": {
		format:    "vstm",
		mediaType: "application/vnd.ms-visio.template.macroEnabled.12",
		mainPart:  "/visio/document.xml",
	},
}

func detectOOXMLFormat(file *zip.File) (FileFormat, bool) {
	reader, err := file.Open()
	if err != nil {
		return FileFormat{}, false
	}
	defer reader.Close()

	decoder := xml.NewDecoder(io.LimitReader(reader, zipMetadataLimit))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return FileFormat{}, false
		}
		if err != nil {
			return FileFormat{}, false
		}
		start, ok := token.(xml.StartElement)
		if !ok || !strings.EqualFold(start.Name.Local, "Override") {
			continue
		}

		var contentType, partName string
		for _, attribute := range start.Attr {
			switch {
			case strings.EqualFold(attribute.Name.Local, "ContentType"):
				contentType = strings.ToLower(strings.TrimSpace(attribute.Value))
			case strings.EqualFold(attribute.Name.Local, "PartName"):
				partName = "/" + strings.TrimLeft(strings.ToLower(strings.TrimSpace(attribute.Value)), "/")
			}
		}
		detected, found := ooxmlContentTypes[contentType]
		if found && partName == detected.mainPart {
			return newFileFormat(detected.format, detected.mediaType), true
		}
	}
}
