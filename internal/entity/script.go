package entity

type Script struct {
	Core                            bool
	Package, Name, Summary, Runtime string
	Commands                        map[string]string
	Code                            []byte
}
