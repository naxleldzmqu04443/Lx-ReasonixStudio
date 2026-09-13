package agent

// foldBoundary maps a boundary in the working projection back to canonical
// transcript coordinates while preserving any unfurled projection suffix.
type foldBoundary struct {
	Covered        int
	BodySuffixFrom int
}

func mapFoldBoundary(start, bodyLen, priorCovered int, projected bool) foldBoundary {
	start = max(start, 0)
	if !projected {
		return foldBoundary{Covered: start}
	}
	bodyLen = max(bodyLen, 0)
	priorCovered = max(priorCovered, 0)
	if start < bodyLen {
		return foldBoundary{Covered: priorCovered, BodySuffixFrom: start}
	}
	return foldBoundary{Covered: priorCovered + start - bodyLen, BodySuffixFrom: bodyLen}
}
