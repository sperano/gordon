package notice

import "testing"

func TestPRFailedText(t *testing.T) {
	cases := map[string]struct {
		in   PRFailedInfo
		want string
	}{
		"follow-up": {PRFailedInfo{Task: "pr-followup-gordon-7-c5", Message: "pod  `oom`\nkilled", Trigger: "/gordon",
			TaskURL: "https://gordon.example/tasks/41", Drafted: true},
			"KELOS TASK `pr-followup-gordon-7-c5` FAILED.\n\nTHE LAST WORD: `pod 'oom' killed`\n\n" +
				"THAT'S NO BACKEND HICCUP. READ THE LOGS BEFORE YOU RETRY. TO RETRY: COMMENT AGAIN WITH A REQUEST " +
				"STARTING WITH `/gordon`: A NEW COMMENT STARTS A NEW FOLLOW-UP. THE PULL REQUEST IS LEFT A DRAFT: " +
				"THE NEXT FOLLOW-UP THAT SUCCEEDS MARKS IT READY, OR YOU DO.\n\n" +
				"THE TASK IS ON [GORDON](https://gordon.example/tasks/41). SIGN IN AND YOU LAND RIGHT ON IT.\n\n" +
				"WE'VE ALL HAD OUR SOCKS TOSSED AROUND."},
		"follow-up on a pull request Gordon did not draft": {PRFailedInfo{Task: "pr-followup-gordon-7-c5",
			Trigger: "/gordon"},
			"KELOS TASK `pr-followup-gordon-7-c5` FAILED.\n\n" +
				"THAT'S NO BACKEND HICCUP. READ THE LOGS BEFORE YOU RETRY. TO RETRY: COMMENT AGAIN WITH A REQUEST " +
				"STARTING WITH `/gordon`: A NEW COMMENT STARTS A NEW FOLLOW-UP.\n\n" +
				"WE'VE ALL HAD OUR SOCKS TOSSED AROUND."},
		"conflict without a message": {PRFailedInfo{Task: "pr-conflict-0123abcd-7-89abcdef-01234567", Conflict: true,
			Namespace: "kelos-agents"},
			"KELOS TASK `pr-conflict-0123abcd-7-89abcdef-01234567` FAILED.\n\n" +
				"THAT'S NO BACKEND HICCUP. READ THE LOGS BEFORE YOU RETRY. TO RETRY: DELETE THE FAILED TASK " +
				"(`kubectl -n kelos-agents delete task pr-conflict-0123abcd-7-89abcdef-01234567`, OR WAIT FOR ITS TTL); " +
				"THE NEXT CONFLICT SCAN STARTS A NEW ONE WHILE THE CONFLICT LASTS.\n\n" +
				"WE'VE ALL HAD OUR SOCKS TOSSED AROUND."},
		"restartable follow-up": {PRFailedInfo{Task: "pr-followup-gordon-7-c5", Trigger: "/gordon", Restartable: true},
			"KELOS TASK `pr-followup-gordon-7-c5` FAILED.\n\n" +
				"THAT'S NO BACKEND HICCUP. READ THE LOGS BEFORE YOU RETRY. TO RETRY: RESTART IT (THE WEB APP'S " +
				"RESTART, OR `restart_task` FROM AN ASK): IT DELETES THE FAILED TASK AND STARTS THE SAME RUN AGAIN; " +
				"OR COMMENT AGAIN WITH A REQUEST STARTING WITH `/gordon`: A NEW COMMENT STARTS A NEW FOLLOW-UP.\n\n" +
				"WE'VE ALL HAD OUR SOCKS TOSSED AROUND."},
		"restartable conflict": {PRFailedInfo{Task: "pr-conflict-0123abcd-7-89abcdef-01234567", Conflict: true,
			Namespace: "kelos-agents", Restartable: true},
			"KELOS TASK `pr-conflict-0123abcd-7-89abcdef-01234567` FAILED.\n\n" +
				"THAT'S NO BACKEND HICCUP. READ THE LOGS BEFORE YOU RETRY. TO RETRY: RESTART IT (THE WEB APP'S " +
				"RESTART, OR `restart_task` FROM AN ASK): IT DELETES THE FAILED TASK AND STARTS THE SAME RUN AGAIN; " +
				"OR DELETE THE FAILED TASK " +
				"(`kubectl -n kelos-agents delete task pr-conflict-0123abcd-7-89abcdef-01234567`, OR WAIT FOR ITS TTL); " +
				"THE NEXT CONFLICT SCAN STARTS A NEW ONE WHILE THE CONFLICT LASTS.\n\n" +
				"WE'VE ALL HAD OUR SOCKS TOSSED AROUND."},
	}
	for name, c := range cases {
		if got := PRFailedText(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}
