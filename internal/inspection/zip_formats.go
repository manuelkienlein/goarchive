package inspection

import (
	"archive/zip"
	"io"
	"path"
	"strings"
)

const zipMetadataLimit = 1 << 20

var zipMIMEFormats = map[string]string{
	"application/epub+zip":                                     "epub",
	"application/vnd.oasis.opendocument.chart":                 "odc",
	"application/vnd.oasis.opendocument.chart-template":        "otc",
	"application/vnd.oasis.opendocument.database":              "odb",
	"application/vnd.oasis.opendocument.formula":               "odf",
	"application/vnd.oasis.opendocument.formula-template":      "otf",
	"application/vnd.oasis.opendocument.graphics":              "odg",
	"application/vnd.oasis.opendocument.graphics-template":     "otg",
	"application/vnd.oasis.opendocument.image":                 "odi",
	"application/vnd.oasis.opendocument.image-template":        "oti",
	"application/vnd.oasis.opendocument.presentation":          "odp",
	"application/vnd.oasis.opendocument.presentation-template": "otp",
	"application/vnd.oasis.opendocument.spreadsheet":           "ods",
	"application/vnd.oasis.opendocument.spreadsheet-template":  "ots",
	"application/vnd.oasis.opendocument.text":                  "odt",
	"application/vnd.oasis.opendocument.text-master":           "odm",
	"application/vnd.oasis.opendocument.text-template":         "ott",
	"application/vnd.oasis.opendocument.text-web":              "oth",
	"application/vnd.sun.xml.calc":                             "sxc",
	"application/vnd.sun.xml.draw":                             "sxd",
	"application/vnd.sun.xml.impress":                          "sxi",
	"application/vnd.sun.xml.writer":                           "sxw",
}

func detectZIPFormat(filePath string) (FileFormat, bool) {
	reader, err := zip.OpenReader(filePath)
	if err != nil {
		return FileFormat{}, false
	}
	defer reader.Close()

	var contentTypes *zip.File
	markers := zipPackageMarkers{}
	for _, file := range reader.File {
		name := normalizeZIPName(file.Name)
		switch name {
		case "mimetype":
			if detected, found := detectMIMEPackage(file); found {
				return detected, true
			}
		case "[content_types].xml":
			contentTypes = file
		}
		markers.record(name)
	}

	if contentTypes != nil {
		if detected, found := detectOOXMLFormat(contentTypes); found {
			return detected, true
		}
	}
	if detected, found := markers.detect(contentTypes != nil); found {
		return detected, true
	}
	// Opening the central directory succeeded, so it is definitively a ZIP even
	// when a shallow header matcher guessed a more specific package type.
	return newFileFormat("zip", zipMediaType), true
}

type zipPackageMarkers struct {
	word, spreadsheet, presentation, visio bool
	jar, war, ear                          bool
	androidManifest, dex, classesJAR       bool
	androidBundle, androidResources        bool
	androidRText, androidNativeLibrary     bool
	kmz, threeMF, xps                      bool
	ipa, wheel, nuget                      bool
}

func (markers *zipPackageMarkers) record(name string) {
	switch {
	case strings.HasPrefix(name, "word/"):
		markers.word = true
	case strings.HasPrefix(name, "xl/"):
		markers.spreadsheet = true
	case strings.HasPrefix(name, "ppt/"):
		markers.presentation = true
	case strings.HasPrefix(name, "visio/"):
		markers.visio = true
	}

	switch {
	case name == "meta-inf/manifest.mf":
		markers.jar = true
	case name == "web-inf/web.xml":
		markers.war = true
	case name == "meta-inf/application.xml":
		markers.ear = true
	case name == "androidmanifest.xml":
		markers.androidManifest = true
	case name == "classes.dex":
		markers.dex = true
	case name == "classes.jar":
		markers.classesJAR = true
	case name == "bundleconfig.pb":
		markers.androidBundle = true
	case name == "resources.arsc":
		markers.androidResources = true
	case name == "r.txt":
		markers.androidRText = true
	case strings.HasPrefix(name, "lib/") && strings.HasSuffix(name, ".so"):
		markers.androidNativeLibrary = true
	case strings.HasPrefix(name, "base/manifest/") && strings.HasSuffix(name, "/androidmanifest.xml"):
		markers.androidManifest = true
	case name == "doc.kml":
		markers.kmz = true
	case name == "3d/3dmodel.model":
		markers.threeMF = true
	case name == "fixeddocseq.fdseq":
		markers.xps = true
	case strings.HasPrefix(name, "payload/") && strings.Contains(name, ".app/") && strings.HasSuffix(name, "/info.plist"):
		markers.ipa = true
	case strings.Contains(name, ".dist-info/") && strings.HasSuffix(name, "/wheel"):
		markers.wheel = true
	case !strings.Contains(name, "/") && strings.HasSuffix(name, ".nuspec"):
		markers.nuget = true
	}
}

func (markers zipPackageMarkers) detect(hasContentTypes bool) (FileFormat, bool) {
	switch {
	case markers.androidBundle && markers.androidManifest:
		return newFileFormat("aab", zipMediaType), true
	case markers.androidManifest && (markers.dex || markers.androidResources || markers.androidNativeLibrary):
		return newFileFormat("apk", "application/vnd.android.package-archive"), true
	case markers.androidManifest && (markers.classesJAR || markers.androidRText):
		return newFileFormat("aar", zipMediaType), true
	case markers.threeMF:
		return newFileFormat("3mf", "model/3mf"), true
	case markers.xps:
		return newFileFormat("xps", "application/vnd.ms-xpsdocument"), true
	case markers.kmz:
		return newFileFormat("kmz", "application/vnd.google-earth.kmz"), true
	case markers.war:
		return newFileFormat("war", "application/java-archive"), true
	case markers.ear:
		return newFileFormat("ear", "application/java-archive"), true
	case markers.ipa:
		return newFileFormat("ipa", zipMediaType), true
	case markers.wheel:
		return newFileFormat("whl", zipMediaType), true
	case markers.nuget:
		return newFileFormat("nupkg", zipMediaType), true
	case hasContentTypes && markers.word:
		return newFileFormat("docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"), true
	case hasContentTypes && markers.spreadsheet:
		return newFileFormat("xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"), true
	case hasContentTypes && markers.presentation:
		return newFileFormat("pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation"), true
	case hasContentTypes && markers.visio:
		return newFileFormat("vsdx", "application/vnd.ms-visio.drawing"), true
	case markers.jar:
		return newFileFormat("jar", "application/java-archive"), true
	default:
		return FileFormat{}, false
	}
}

func detectMIMEPackage(file *zip.File) (FileFormat, bool) {
	value, ok := readLimitedZIPEntry(file)
	if !ok {
		return FileFormat{}, false
	}
	mediaType := normalizeMediaType(strings.TrimSpace(string(value)))
	format, found := zipMIMEFormats[mediaType]
	if !found {
		return FileFormat{}, false
	}
	return newFileFormat(format, mediaType), true
}

func readLimitedZIPEntry(file *zip.File) ([]byte, bool) {
	reader, err := file.Open()
	if err != nil {
		return nil, false
	}
	defer reader.Close()

	value, err := io.ReadAll(io.LimitReader(reader, zipMetadataLimit+1))
	if err != nil || len(value) > zipMetadataLimit {
		return nil, false
	}
	return value, true
}

func normalizeZIPName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	return strings.ToLower(name)
}
