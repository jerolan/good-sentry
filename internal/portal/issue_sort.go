package portal

type issueSort struct {
	Code        string
	Label       string
	nativeOrder string
	sharedOrder string
}

const (
	nativeIssuePriority = "LOG(10, count(*)) + EXTRACT(EPOCH FROM max(e.received_at)) / 300000"
	sharedIssuePriority = "LOG(10, GREATEST(x.count, 1)) + EXTRACT(EPOCH FROM x.last_seen) / 300000"
)

var issueSortOptions = [...]issueSort{
	{"-last_seen", "Last seen", "max(e.received_at) DESC", "x.last_seen DESC"},
	{"first_seen", "First seen", "min(e.received_at) ASC", "i.first_seen ASC"},
	{"-count", "Most frequent", "count(*) DESC", "x.count DESC"},
	{"count", "Least frequent", "count(*) ASC", "x.count ASC"},
	{"-priority", "Highest priority", nativeIssuePriority + " DESC", sharedIssuePriority + " DESC"},
	{"priority", "Lowest priority", nativeIssuePriority + " ASC", sharedIssuePriority + " ASC"},
}

func parseIssueSort(code string) (issueSort, bool) {
	if code == "" {
		return issueSortOptions[0], true
	}
	for _, sort := range issueSortOptions {
		if sort.Code == code {
			return sort, true
		}
	}
	return issueSort{}, false
}
