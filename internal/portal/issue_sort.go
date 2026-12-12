package portal

type issueSort struct {
	Code        string
	Label       string
	sharedOrder string
}

const issuePriority = "LOG(10, GREATEST(x.count, 1)) + EXTRACT(EPOCH FROM x.last_seen) / 300000"

var issueSortOptions = [...]issueSort{
	{"-last_seen", "Last seen", "x.last_seen DESC"},
	{"first_seen", "First seen", "i.first_seen ASC"},
	{"-count", "Most frequent", "x.count DESC"},
	{"count", "Least frequent", "x.count ASC"},
	{"-priority", "Highest priority", issuePriority + " DESC"},
	{"priority", "Lowest priority", issuePriority + " ASC"},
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
