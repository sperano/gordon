package profile

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The steps' built-in bounds: each the default of its post_merge_steps
// limit and the most that limit may be.
const (
	// MaxSteps bounds the steps one task declares.
	MaxSteps = 20
	// MaxStepArgs bounds a recipe's max_args.
	MaxStepArgs = 16
	// MaxStepArgLength bounds one argument.
	MaxStepArgLength = 200
	// MaxStepLogBytes bounds the log a step's transcript entry keeps: its
	// end, where a failure shows.
	MaxStepLogBytes = 64 << 10
	// MinStepLogBytes is the least max_log_bytes may be: room for the cut
	// marker and a failure's last lines.
	MinStepLogBytes = 1 << 10
)

// maxArgPattern bounds an argument rule's pattern.
const maxArgPattern = 1024

// StepLimits are post_merge_steps.limits: each 0 for its built-in
// bound, else 1 (MinStepLogBytes for max_log_bytes) to that bound.
type StepLimits struct {
	MaxSteps     int `json:"max_steps,omitempty"`
	MaxArgs      int `json:"max_args,omitempty"`
	MaxArgLength int `json:"max_arg_length,omitempty"`
	MaxLogBytes  int `json:"max_log_bytes,omitempty"`
}

func orBound(v, bound int) int {
	if v == 0 {
		return bound
	}
	return v
}

// Steps is how many steps one task may declare.
func (l StepLimits) Steps() int { return orBound(l.MaxSteps, MaxSteps) }

// Args is the most arguments a recipe may take (its max_args' bound).
func (l StepLimits) Args() int { return orBound(l.MaxArgs, MaxStepArgs) }

// ArgLength is the longest argument.
func (l StepLimits) ArgLength() int { return orBound(l.MaxArgLength, MaxStepArgLength) }

// LogBytes is the most of a step's log its transcript entry keeps.
func (l StepLimits) LogBytes() int { return orBound(l.MaxLogBytes, MaxStepLogBytes) }

func (l StepLimits) check() error {
	for _, b := range []struct {
		key                 string
		v, minimum, maximum int
	}{{"max_steps", l.MaxSteps, 1, MaxSteps}, {"max_args", l.MaxArgs, 1, MaxStepArgs},
		{"max_arg_length", l.MaxArgLength, 1, MaxStepArgLength},
		{"max_log_bytes", l.MaxLogBytes, MinStepLogBytes, MaxStepLogBytes}} {
		if b.v < 0 || b.v > b.maximum {
			return fmt.Errorf("%s must be 0 (the default, %d) to %d", b.key, b.maximum, b.maximum)
		}
		if b.v != 0 && b.v < b.minimum {
			return fmt.Errorf("%s must be 0 (the default, %d) or %d to %d", b.key, b.maximum, b.minimum, b.maximum)
		}
	}
	return nil
}

// ArgRule is the rule of one argument position: an anchored regular
// expression (Go syntax) its value must match whole, or the values it
// may take. Both empty is the floor alone.
type ArgRule struct {
	Pattern string   `json:"pattern,omitempty"`
	Enum    []string `json:"enum,omitempty"`
}

// anchored compiles a rule's pattern to match a whole argument. The
// pattern must compile on its own first: an unbalanced one such as
// `x)|(y` would otherwise close the wrapping group and lose an anchor.
func (a ArgRule) anchored() (*regexp.Regexp, error) {
	if _, err := regexp.Compile(a.Pattern); err != nil {
		return nil, err
	}
	return regexp.Compile(`^(?:` + a.Pattern + `)$`)
}

// checkFloor refuses an argument no recipe may take: longer than the
// limit, or not one word of stepArg.
func (s PostMergeSteps) checkFloor(arg string) error {
	if max := s.Limits.ArgLength(); len(arg) > max || !stepArg.MatchString(arg) {
		return fmt.Errorf("argument %q: want 1 to %d characters of A-Z a-z 0-9 . _ : / = @ + , - "+
			"not starting with -", arg, max)
	}
	return nil
}

// CheckArgs refuses arguments a recipe does not take: fewer than its
// min_args, more than its max_args, one under the floor (checkFloor), or
// one its position's rule refuses.
func (s PostMergeSteps) CheckArgs(r Recipe, args []string) error {
	if len(args) < r.MinArgs {
		return fmt.Errorf("recipe %q takes at least %d arguments", r.Name, r.MinArgs)
	}
	if len(args) > r.MaxArgs {
		return fmt.Errorf("recipe %q takes at most %d arguments", r.Name, r.MaxArgs)
	}
	for i, a := range args {
		if err := s.checkFloor(a); err != nil {
			return err
		}
		if i < len(r.Args) {
			if err := r.Args[i].check(r.Name, i+1, a); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a ArgRule) check(recipe string, position int, arg string) error {
	if len(a.Enum) > 0 && !slices.Contains(a.Enum, arg) {
		return fmt.Errorf("argument %d %q: recipe %q takes one of %s", position, arg, recipe,
			strings.Join(a.Enum, ", "))
	}
	if a.Pattern == "" {
		return nil
	}
	re, err := a.anchored()
	if err != nil {
		return fmt.Errorf("argument %d: recipe %q's pattern does not compile", position, recipe)
	}
	if !re.MatchString(arg) {
		return fmt.Errorf("argument %d %q does not match recipe %q's pattern %s", position, arg, recipe, a.Pattern)
	}
	return nil
}

// checkArgRules refuses a recipe's argument rules that are out of range
// or could never admit an argument: min_args or max_args out of 0 to the
// args limit or crossed, more position rules than max_args, a rule with
// both pattern and enum, a pattern too long or that does not compile,
// an enum value under the floor, and a recipe without the go with an
// unruled position (checkUnattendedArgs).
func (s PostMergeSteps) checkArgRules(r Recipe) error {
	if max := s.Limits.Args(); r.MaxArgs < 0 || r.MaxArgs > max {
		return fmt.Errorf("max_args must be 0 to %d", max)
	}
	if r.MinArgs < 0 || r.MinArgs > r.MaxArgs {
		return fmt.Errorf("min_args must be 0 to max_args (%d)", r.MaxArgs)
	}
	if len(r.Args) > r.MaxArgs {
		return fmt.Errorf("args has %d rules, more than max_args (%d)", len(r.Args), r.MaxArgs)
	}
	for i, a := range r.Args {
		if err := s.checkArgRule(a); err != nil {
			return fmt.Errorf("args %d: %w", i+1, err)
		}
	}
	return checkUnattendedArgs(r)
}

// checkUnattendedArgs refuses a recipe that runs without the owner's go
// and leaves an argument position to the floor alone: nobody approves
// the arguments the declaring agent picks for it, so the routing file
// must bound each one with a pattern or an enum.
func checkUnattendedArgs(r Recipe) error {
	if r.GoRequired() {
		return nil
	}
	for i := range r.MaxArgs {
		if i >= len(r.Args) || (r.Args[i].Pattern == "" && len(r.Args[i].Enum) == 0) {
			return fmt.Errorf("requires_go false needs a pattern or enum for each of its max_args arguments; "+
				"argument %d has none", i+1)
		}
	}
	return nil
}

func (s PostMergeSteps) checkArgRule(a ArgRule) error {
	if a.Pattern != "" && len(a.Enum) > 0 {
		return fmt.Errorf("set pattern or enum, not both")
	}
	for _, v := range a.Enum {
		if err := s.checkFloor(v); err != nil {
			return fmt.Errorf("enum: %w", err)
		}
	}
	if a.Pattern == "" {
		return nil
	}
	if len(a.Pattern) > maxArgPattern {
		return fmt.Errorf("pattern is longer than %d characters", maxArgPattern)
	}
	if _, err := a.anchored(); err != nil {
		return fmt.Errorf("pattern does not compile: %v", err)
	}
	return nil
}

// checkCommand refuses a command of more than maxCommandWords words or
// with a word that is empty or holds a blank.
func (s PostMergeSteps) checkCommand() error {
	if len(s.Command) > maxCommandWords {
		return fmt.Errorf("command has more than %d words", maxCommandWords)
	}
	for _, w := range s.Command {
		if !commandWord.MatchString(w) {
			return fmt.Errorf("command word %q is empty or holds a blank", w)
		}
	}
	return nil
}
