use clap::Parser;

use super::*;

fn parse(args: &[&str]) -> Result<Cli, clap::Error> {
    Cli::try_parse_from([&["gordon-tui", "--server", "https://g.example"], args].concat())
}

#[test]
fn no_subcommand_is_the_interactive_client() {
    let cli = parse(&[]).unwrap();
    assert!(cli.command.is_none());
    assert_eq!(cli.conn.server, "https://g.example");
    assert!(!cli.conn.allow_http);
}

#[test]
fn ask_takes_one_target_and_joins_the_question() {
    let cli = parse(&["ask", "--task", "151", "why", "this?"]).unwrap();
    let Some(Command::Ask {
        task,
        project,
        global,
        timeout,
        question,
    }) = cli.command
    else {
        panic!()
    };
    assert_eq!(target(task, project, global), Target::Task("151".into()));
    assert_eq!(question.join(" "), "why this?");
    assert_eq!(timeout, ask::DEFAULT_TIMEOUT.as_secs());
    let cli = parse(&["ask", "--project", "gordon", "--timeout", "5", "q"]).unwrap();
    let Some(Command::Ask {
        task,
        project,
        global,
        timeout,
        ..
    }) = cli.command
    else {
        panic!()
    };
    assert_eq!(
        target(task, project, global),
        Target::Chat(Chat::Project("gordon".into()))
    );
    assert_eq!(timeout, 5);
    let cli = parse(&["ask", "--global", "q"]).unwrap();
    let Some(Command::Ask {
        task,
        project,
        global,
        ..
    }) = cli.command
    else {
        panic!()
    };
    assert_eq!(target(task, project, global), Target::Chat(Chat::Global));
}

#[test]
fn ask_refuses_no_target_two_targets_or_no_question() {
    use clap::error::ErrorKind;
    assert_eq!(
        parse(&["ask", "q"]).unwrap_err().kind(),
        ErrorKind::MissingRequiredArgument
    );
    assert_eq!(
        parse(&["ask", "--task", "1", "--global", "q"])
            .unwrap_err()
            .kind(),
        ErrorKind::ArgumentConflict
    );
    assert_eq!(
        parse(&["ask", "--project", "p", "--global", "q"])
            .unwrap_err()
            .kind(),
        ErrorKind::ArgumentConflict
    );
    assert_eq!(
        parse(&["ask", "--task", "1"]).unwrap_err().kind(),
        ErrorKind::MissingRequiredArgument
    );
}

#[test]
fn the_cli_is_well_formed() {
    use clap::CommandFactory;
    Cli::command().debug_assert();
}
