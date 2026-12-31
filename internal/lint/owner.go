package lint

// Who can clear a finding of a rule (F-0726).
const (
	OwnerAgent  = "agent"
	OwnerPerson = "person"
)

// ownerRules names every rule of RuleOrder on purpose: silence is not "agent".
// The person's rules are the calls an agent may not make (accept, re-approve,
// answer) or should not (retire or confirm knowledge). The owner changes who is
// called, never the severity: advisoryRules decides that.
var ownerRules = map[string]string{
	// the person's
	RuleStaleReady:               OwnerPerson,
	RuleStaleNote:                OwnerPerson,
	RuleStaleDecision:            OwnerPerson,
	RuleOpenClarification:        OwnerPerson,
	RuleSpecChangedAfterApproval: OwnerPerson,
	RuleDuplicateLive:            OwnerPerson,
	RuleStalePending:             OwnerPerson,
	RuleReviewDue:                OwnerPerson,
	RuleInstructionInContent:     OwnerPerson,
	RuleDirectionBehind:          OwnerPerson,
	RuleDirectionTooLong:         OwnerPerson,
	// the agent's
	RuleRefToSuperseded:        OwnerAgent,
	RuleBaseRefNotInForce:      OwnerAgent,
	RuleBaseRefNotFound:        OwnerAgent,
	RuleBaseNotChecked:         OwnerAgent,
	RuleBrokenLink:             OwnerAgent,
	RuleOrphanContent:          OwnerAgent,
	RuleMissingGateDoc:         OwnerAgent,
	RuleWikiSourceUnknown:      OwnerAgent,
	RuleParentNotFound:         OwnerAgent,
	RuleParentTerminal:         OwnerAgent,
	RuleEpicOpenChildren:       OwnerAgent,
	RuleEpicBehindChildren:     OwnerAgent,
	RuleEpicUnplanned:          OwnerAgent,
	RuleStaleCandidate:         OwnerAgent,
	RuleStaleWork:              OwnerAgent,
	RuleIncompleteDoc:          OwnerAgent,
	RuleUntaggedLive:           OwnerAgent,
	RuleUnregisteredSource:     OwnerAgent,
	RuleDriftSuspect:           OwnerAgent,
	RuleClarifyUnescapedPipe:   OwnerAgent,
	RuleClarifyManyRecommended: OwnerAgent,
	RuleCapabilityOrphan:       OwnerAgent,
	RuleResultMissingEvidence:  OwnerAgent,
	RuleResultMissingGauntlet:  OwnerAgent,
	RuleSpecMissingBar:         OwnerAgent,
	RulePreconditionMalformed:  OwnerAgent,
	RuleErrataPending:          OwnerAgent,
	RuleRunStalled:             OwnerAgent,
	RuleAppendedAmendment:      OwnerAgent,
	RuleStatusInBody:           OwnerAgent,
	RuleWorkOutlivedFeature:    OwnerAgent,
	RuleSpecCLILiteralPT:       OwnerAgent,
	RulePlanOlderThanSpec:      OwnerAgent,
	RuleHookCitesMissingRule:   OwnerAgent,
	RuleCriterionWithoutTest:   OwnerAgent,
	RuleOrphanCriterionTest:    OwnerAgent,
	RuleCriterionTestsConfig:   OwnerAgent,
	RuleComponentSingleUse:     OwnerAgent,
	RuleComponentSameRoot:      OwnerAgent,
	RuleComponentNoteOnly:      OwnerAgent,
	RuleNoteUnreachable:        OwnerAgent,
	RuleReferenceGone:          OwnerAgent,
	RuleInstructionBrokenPath:  OwnerAgent,
	RuleInstructionFileLagging: OwnerAgent,
	RuleForbiddenTerm:          OwnerAgent,
	RuleNoteUndelivered:        OwnerAgent,
	RuleEpicMarkOtherChild:     OwnerAgent,
	RuleCitedCodeChanged:       OwnerAgent,
	RuleOverdueCaveat:          OwnerAgent,
	RuleDeadTrigger:            OwnerAgent,
	RuleEnforcesInactive:       OwnerAgent,
	RuleEnforcesGone:           OwnerAgent,
}

// Owner says who can clear a finding of rule.
func Owner(rule string) string { return ownerRules[rule] }
