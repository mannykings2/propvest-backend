package services

// normalisePagination applies the API's paging defaults and its 100-row ceiling.
//
// The repository clamps for the query it builds, but the response metadata is
// computed from the values the service holds, so both have to agree — a page
// size of 0 would otherwise be reported as a page of nothing. One helper, used
// by every list a handler can page through.
func normalisePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}
