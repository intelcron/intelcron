// Package alerting is the alerting bounded context (ADR-0007): Channels and the Organization's Slack and Mattermost
// bot tokens, Alert rules on Queries, the Alerts a complete Run fires, and sending one message per rule and Run
// (ADR-0014). Asset matching follows with Assets.
//
// Layout: domain/ (standard library only), app/command and app/query (declare the interfaces they need),
// adapters/postgres (Channels, rules, Alerts, deliveries, tokens) and adapters/notify (email, Slack, Mattermost),
// ports/ (HTTP handlers and the evaluate_run and send_alert River workers). Other contexts never import its
// adapters or read its tables; it learns about Queries, Runs and Observables through their app layers, wired in cmd.
package alerting
