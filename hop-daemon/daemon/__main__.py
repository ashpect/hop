"""Allow `python3 -m daemon [--port ... --name ... ]`."""

from .server import main

if __name__ == "__main__":
    main()
