package words

// RepoReview names the review a repository defines for a PR, as "adr
// review", or "" for the standard review. The view and the plain printer
// both say it this way.
func RepoReview(name string) string {
	if name == "" {
		return ""
	}
	return name + " review"
}
