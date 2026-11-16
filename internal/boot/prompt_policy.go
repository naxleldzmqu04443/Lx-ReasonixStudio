package boot

import "reasonix/internal/config"

// corePolicies is every block appended to the base prompt at boot, in order.
// One list so a policy cannot be added to the prefix without the tests that
// strip it back off knowing about it.
var corePolicies = []string{
	config.UserDecisionPolicy,
	config.WorkPracticePolicy,
	config.ToolBatchPolicy,
	config.LanguagePolicy,
}

// appendBackgroundJobWaitPolicy adds the optional background-job wait contract
// to the cache-stable prefix. It is left out only when the desktop switch says
// so, so a session that never touches the switch keeps one stable prefix.
func appendBackgroundJobWaitPolicy(prompt string, enabled bool) string {
	if enabled {
		prompt += "\n\n" + config.BackgroundJobWaitPolicy
	}
	return prompt
}

func appendCorePolicies(prompt string, optimized bool) string {
	for _, policy := range corePolicies {
		if optimized && policy == config.WorkPracticePolicy {
			policy = config.OptimizedWorkPracticePolicy
		}
		prompt += "\n\n" + policy
	}
	return prompt
}

func appendOfflineEnvironmentNote(prompt string, offline bool) string {
	if offline {
		prompt += "\n\n" + config.OfflineEnvironmentNote
	}
	return prompt
}
