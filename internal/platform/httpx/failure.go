package httpx

import "fmt"

type Failure struct {
	Status int
	Kind   string
	Detail string
}

func (f *Failure) Error() string {
	return fmt.Sprintf("%d %s: %s", f.Status, f.Kind, f.Detail)
}

func FailAs(status int, kind, detail string) *Failure {
	return &Failure{Status: status, Kind: kind, Detail: detail}
}

func Fail(status int, detail string) *Failure {
	return FailAs(status, TypeBlank, detail)
}
