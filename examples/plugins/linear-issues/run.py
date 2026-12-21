#!/usr/bin/env python3
"""Airhelm local source plugin for Linear Issues (requires LINEAR_API_KEY)."""

import json
import os
import sys
import urllib.error
import urllib.request

LINEAR_GRAPHQL_URL = "https://api.linear.app/graphql"


def graphql_query(api_key: str, query: str, variables: dict) -> dict:
    payload = json.dumps({"query": query, "variables": variables}).encode("utf-8")
    req = urllib.request.Request(
        LINEAR_GRAPHQL_URL,
        data=payload,
        headers={
            "Content-Type": "application/json",
            "Authorization": api_key,
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=12) as resp:
            data = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")
        raise RuntimeError(f"Linear API HTTP {exc.code}: {body[:200]}") from exc
    if data.get("errors"):
        msg = data["errors"][0].get("message", "Linear GraphQL error")
        raise RuntimeError(msg)
    return data.get("data") or {}


def normalize_issue(issue: dict) -> dict:
    desc = (issue.get("description") or "").strip()
    labels = [
        n.get("name")
        for n in ((issue.get("labels") or {}).get("nodes") or [])
        if isinstance(n, dict) and n.get("name")
    ]
    state = (issue.get("state") or {}).get("name") or ""
    creator = (issue.get("creator") or {}).get("name") or ""
    identifier = issue.get("identifier") or issue.get("id") or ""
    return {
        "id": str(identifier),
        "title": issue.get("title") or f"Issue {identifier}",
        "summary": desc[:240],
        "body": desc,
        "author": creator,
        "status": state,
        "url": issue.get("url") or "",
        "tags": labels,
        "updatedAt": issue.get("updatedAt") or issue.get("createdAt") or "",
    }


def main() -> None:
    api_key = (os.environ.get("LINEAR_API_KEY") or "").strip()
    if not api_key:
        sys.stderr.write("LINEAR_API_KEY is not set. Export it in your shell or daemon environment before starting airhelm.\n")
        sys.exit(1)

    action = os.environ.get("AIRHELM_PLUGIN_ACTION") or (sys.argv[1] if len(sys.argv) > 1 else "list")
    query_str = (os.environ.get("AIRHELM_PLUGIN_QUERY") or "").strip()
    item_id = (os.environ.get("AIRHELM_PLUGIN_ITEM_ID") or (sys.argv[2] if len(sys.argv) > 2 else "")).strip()
    try:
        limit = min(max(int(os.environ.get("AIRHELM_PLUGIN_LIMIT") or "15"), 1), 50)
    except ValueError:
        limit = 15

    if action == "detail":
        if not item_id:
            raise RuntimeError("missing Linear issue identifier")
        gql = """
        query IssueDetail($id: String!) {
          issue(id: $id) {
            id
            identifier
            title
            description
            url
            createdAt
            updatedAt
            state { name }
            creator { name }
            labels { nodes { name } }
          }
        }
        """
        data = graphql_query(api_key, gql, {"id": item_id})
        issue = data.get("issue")
        if not issue:
            raise RuntimeError(f"Linear issue not found: {item_id}")
        sys.stdout.write(json.dumps(normalize_issue(issue), ensure_ascii=False))
        return

    filter_obj: dict = {"state": {"type": {"nin": ["completed", "canceled"]}}}
    if query_str:
        if query_str.isupper() and query_str.isalnum() and len(query_str) <= 10:
            filter_obj["team"] = {"key": {"eq": query_str}}
        else:
            filter_obj["title"] = {"containsIgnoreCase": query_str}

    gql = """
    query ListIssues($first: Int!, $filter: IssueFilter) {
      issues(first: $first, filter: $filter, orderBy: updatedAt) {
        nodes {
          id
          identifier
          title
          description
          url
          createdAt
          updatedAt
          state { name }
          creator { name }
          labels { nodes { name } }
        }
      }
    }
    """
    data = graphql_query(api_key, gql, {"first": limit, "filter": filter_obj})
    nodes = ((data.get("issues") or {}).get("nodes")) or []
    items = [normalize_issue(n) for n in nodes if isinstance(n, dict)]
    sys.stdout.write(json.dumps({
        "items": items,
        "hasMore": len(items) >= limit and limit < 50,
    }, ensure_ascii=False))


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        sys.stderr.write(str(exc) + "\n")
        sys.exit(1)
