"""Per-scope handlers. Each executes exactly one (resource_type, action).

The registry in dispatch.py maps a scope to one of these; nothing else in the
daemon is reachable for a given hop. That lookup IS the "mount only the granted
scope" boundary.
"""
