package queries

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	queryName      = regexp.MustCompile(`(?m)^-- name: (\w+).*$`)
	scopedRead     = regexp.MustCompile(`\bWHERE\b[^;]*\buser_id = @user_id\b|\bFROM users WHERE id = @user_id\b|\bUPDATE users SET [^;]* WHERE id = @user_id\b`)
	scopedInsert   = regexp.MustCompile(`^INSERT INTO \w+ (?:AS \w+ )?\([^)]*\buser_id\b[^)]*\)[^;]*@user_id\b`)
	conflictTarget = regexp.MustCompile(`\bON CONFLICT\b\s*(\([^)]*\))?`)
)

var worksWithoutOneUser = []string{"FindOrCreateUser", "RotateSession", "EndSession", "ListUsers", "ListBookstores"}

func scoped(statement string) bool {
	if strings.HasPrefix(statement, "INSERT") {
		conflict := conflictTarget.FindStringSubmatch(statement)
		return scopedInsert.MatchString(statement) &&
			(conflict == nil || strings.Contains(conflict[1], "user_id"))
	}
	return scopedRead.MatchString(statement)
}

func TestEveryQueryIsScopedToOneUser(t *testing.T) {
	files, err := filepath.Glob("*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("found %d query files, error %v", len(files), err)
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		names := queryName.FindAllStringSubmatch(string(content), -1)
		statements := queryName.Split(string(content), -1)[1:]
		if len(statements) == 0 {
			t.Errorf("%s has no named queries", file)
		}
		for i, statement := range statements {
			if !scoped(strings.TrimSpace(statement)) && !slices.Contains(worksWithoutOneUser, names[i][1]) {
				t.Errorf("%s: %s is not scoped to @user_id", file, names[i][1])
			}
		}
	}
}

func TestScopedCatchesUnscopedQueries(t *testing.T) {
	for statement, want := range map[string]bool{
		"SELECT * FROM books WHERE user_id = @user_id AND id = @id;":                                        true,
		"SELECT * FROM books WHERE id = @id;":                                                               false,
		"SELECT user_id FROM books;":                                                                        false,
		"SELECT * FROM users WHERE id = @user_id;":                                                          true,
		"SELECT * FROM books WHERE id = @user_id;":                                                          false,
		"DELETE FROM books WHERE id = @id;":                                                                 false,
		"UPDATE books SET title = @title WHERE user_id = @user_id;":                                         true,
		"UPDATE books SET user_id = @user_id WHERE id = @id;":                                               false,
		"UPDATE users SET purged_before = 1 WHERE id = @user_id;":                                           true,
		"UPDATE users SET purged_before = 1;":                                                               false,
		"INSERT INTO books (id) VALUES (@id);":                                                              false,
		"INSERT INTO books (user_id, id) VALUES (@user_id, @id);":                                           true,
		"INSERT INTO books (user_id, id) VALUES (@user_id, @id) ON CONFLICT (id) DO NOTHING;":               false,
		"INSERT INTO books AS b (user_id, id) VALUES (@user_id, @id) ON CONFLICT (user_id, id) DO NOTHING;": true,
	} {
		if scoped(statement) != want {
			t.Errorf("scoped(%q) = %v, want %v", statement, !want, want)
		}
	}
}
