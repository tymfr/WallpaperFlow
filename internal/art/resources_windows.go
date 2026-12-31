package art

import "embed"

// Embedded resources are shared read-only with the native application.

//go:embed ai-prompts.txt
var AITerms string

//go:embed laion-b32.f32
var AIB32 string

//go:embed contour.bin
var ContourModel []byte

//go:embed mesh.bin
var MeshModel []byte

//go:embed skin.bin
var SkinModel []byte

//go:embed sface.bin
var PeopleModel []byte

//go:embed style.bin
var StyleBank string

//go:embed yunet.bin
var SubjectYuNet []byte

//go:embed welcome/*.jpg
var WelcomeArt embed.FS

//go:embed pose.bin
var Bodypose []byte

//go:embed palm.bin
var Bodypalm []byte

//go:embed hand.bin
var Bodyhand []byte
