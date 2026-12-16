#!/usr/bin/env bash
set -euo pipefail

# Colors
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

YES_TO_ALL=false
TARGET_VERSION="${VERSION:-latest}"

# Usage
usage() {
    echo "Usage: $0 [OPTIONS]"
    echo "Options:"
    echo "  -y, --yes       Automatic yes to prompts (non-interactive mode)"
    echo "  -v, --version   Install specific version (default: latest)"
    echo "  --uninstall     Uninstall zshellcheck"
    echo "  -h, --help      Show this help message"
}

# Parse Arguments
while [[ $# -gt 0 ]]; do
    key="$1"
    case $key in
        -y|--yes) 
            YES_TO_ALL=true
            shift
            ;; 
        -v|--version) 
            TARGET_VERSION="$2"
            shift
            shift
            ;; 
        --uninstall) 
            shift
            ;; 
        -h|--help) 
            usage
            exit 0
            ;; 
        *) 
            # Check if it's the uninstall flag passed as $1 in previous logic (legacy support)
            if [[ "$1" == "--uninstall" ]]; then
                shift
            else
                echo "Unknown option: $1"
                usage
                exit 1
            fi
            ;; 
    esac
done

# Check if running in CI
if [[ "${CI:-}" == "true" ]] || [[ "${GITHUB_ACTIONS:-}" == "true" ]]; then
    YES_TO_ALL=true
fi

# Detect Shell Config
detect_shell_config() {
    local shell_name
    shell_name=$(basename "$SHELL")
    case "$shell_name" in
        zsh) echo "$HOME/.zshrc" ;; 
        bash) echo "$HOME/.bashrc" ;; 
        *) echo "" ;; 
    esac
}

# Ask for confirmation (Works with pipes)
ask_yes_no() {
    local prompt="$1"
    
    if [ "$YES_TO_ALL" = true ]; then
        return 0
    fi

    # Try to read from /dev/tty if available (for piped execution like curl | bash)
    if [ -c /dev/tty ]; then
        read -p "$prompt [y/N] " -r REPLY < /dev/tty
        if [[ ! $REPLY =~ ^[Yy]$ ]]; then
            return 1
        fi
        return 0
    elif [ -t 0 ]; then # Fallback to standard stdin check
        read -p "$prompt [y/N] " -r
        if [[ ! $REPLY =~ ^[Yy]$ ]]; then
            return 1
        fi
        return 0
    else
        # Default to NO in non-interactive mode without -y
        return 1
    fi
}

# Check if line exists in file
line_exists() {
    grep -Fq "$1" "$2" 2>/dev/null
}

# Uninstall function
uninstall() {
    echo -e "${YELLOW}Uninstalling zshellcheck...${NC}"
    
    if [ "$EUID" -eq 0 ]; then
        BIN_DIR="/usr/local/bin"
        MAN_DIR="/usr/local/share/man/man1"
        ZSH_COMP_DIR="/usr/local/share/zsh/site-functions"
        BASH_COMP_DIR="/usr/local/share/bash-completion/completions"
    else
        BIN_DIR="$HOME/.local/bin"
        MAN_DIR="$HOME/.local/share/man/man1"
        ZSH_COMP_DIR="$HOME/.local/share/zsh/site-functions"
        BASH_COMP_DIR="$HOME/.local/share/bash-completion/completions"
    fi

    rm -v "$BIN_DIR/zshellcheck" 2>/dev/null || true
    rm -v "$MAN_DIR/zshellcheck.1" 2>/dev/null || true
    rm -v "$ZSH_COMP_DIR/_zshellcheck" 2>/dev/null || true
    rm -v "$BASH_COMP_DIR/zshellcheck" 2>/dev/null || true
    
    echo -e "${GREEN}Uninstallation complete.${NC}"
}

# Re-check uninstall arg logic just in case
if [[ "${1:-}" == "--uninstall" ]] || [[ "${*:-}" == *"--uninstall"* ]]; then
    uninstall
    exit 0
fi

# Banner
echo -e "${BLUE}"
echo ' zshellcheck installer'
echo -e "${NC}"

echo -e "${GREEN}Installing zshellcheck...${NC}"

# --- BUILD OR DOWNLOAD ---

BUILD_SUCCESS=false
TMP_DIR=""

# Cleanup function
cleanup() {
    if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
        rm -rf "$TMP_DIR"
    fi
    # If we built in current dir, we might want to clean up the binary if it was moved successfully?
    # Actually, mv moves it, so it's gone.
    # But if we failed, we might leave it. 
    rm -f zshellcheck 2>/dev/null || true
}
trap cleanup EXIT

# Detect if we are in the source repo
IN_SOURCE_REPO=false
if [ -f "go.mod" ] && [ -d "cmd/zshellcheck" ]; then
    IN_SOURCE_REPO=true
fi

# Try Building from Source
if [ "$IN_SOURCE_REPO" = true ] && command -v go &> /dev/null; then
    # Determine Version
    VERSION="dev"
    if command -v git &> /dev/null && [ -d .git ]; then
        VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo "dev")
    fi

    echo -e "Go found in source repository. Building binary (Version: ${BLUE}${VERSION}${NC})..."
    if go build -ldflags "-X github.com/afadesigns/zshellcheck/pkg/version.Version=${VERSION}" -o zshellcheck ./cmd/zshellcheck; then
        BUILD_SUCCESS=true
        echo -e "${GREEN}Build successful.${NC}"
    else
        echo -e "${RED}Build failed. Falling back to binary download...${NC}"
    fi
fi

if [ "$BUILD_SUCCESS" = false ]; then
    # Use a temp directory for downloading
    TMP_DIR=$(mktemp -d)
    echo -e "Using temporary directory: $TMP_DIR"
    
    # Determine OS/Arch
    OS=$(uname -s)
    ARCH=$(uname -m)
    
    case "$OS" in
        Linux) GOOS="Linux" ;; 
        Darwin) GOOS="Darwin" ;; 
        *) echo -e "${RED}Unsupported OS: $OS${NC}"; exit 1 ;; 
    esac

    case "$ARCH" in
        x86_64) GOARCH="x86_64" ;; 
        aarch64|arm64) GOARCH="arm64" ;; 
        i386) GOARCH="i386" ;; 
        *) echo -e "${RED}Unsupported Arch: $ARCH${NC}"; exit 1 ;; 
    esac

    echo -e "Detected platform: ${BLUE}$GOOS $GOARCH${NC}"

    # Resolve Version — handle both "no releases yet" and normal cases gracefully.
    resolve_latest_tag() {
        local url="$1"
        local response
        # Capture curl's status before handling HTTP errors.
        set +e
        response=$(curl -sSL -w '\n%{http_code}' "$url" 2>&1)
        local curl_rc=$?
        set -e
        local http_code
        http_code=$(printf '%s\n' "$response" | tail -n 1)
        local body
        body=$(printf '%s\n' "$response" | sed '$d')

        if [ "$curl_rc" -ne 0 ]; then
            echo -e "${RED}curl failed (exit $curl_rc) while fetching $url${NC}" >&2
            return 1
        fi
        if [ "$http_code" != "200" ]; then
            echo -e "${YELLOW}GitHub API returned HTTP $http_code for $url${NC}" >&2
            return 1
        fi

        # Release titles and asset names are independent of the tag.
        local key=tag_name
        if [[ "$url" == */tags ]]; then
            key=name
        fi
        awk -F '"' -v key="$key" '
            {
                for (i = 2; i + 2 <= NF; i += 2) {
                    if ($i == key && $(i+1) ~ /^[[:space:]]*:[[:space:]]*$/ &&
                        $(i+2) ~ /^v[0-9][A-Za-z0-9.+_-]*$/) {
                        print $(i+2)
                        exit
                    }
                }
            }
        ' <<< "$body"
    }

    if [ "$TARGET_VERSION" = "latest" ]; then
        RESOLVED_VERSION=""

        # Primary: /releases/latest (the conventional source of truth)
        RESOLVED_VERSION=$(resolve_latest_tag \
            "https://api.github.com/repos/afadesigns/zshellcheck/releases/latest" \
            2>/dev/null || true)

        # Fallback: /tags (used while the project has no published releases yet)
        if [ -z "$RESOLVED_VERSION" ]; then
            echo -e "${YELLOW}No published releases found. Falling back to latest git tag.${NC}"
            RESOLVED_VERSION=$(resolve_latest_tag \
                "https://api.github.com/repos/afadesigns/zshellcheck/tags" \
                2>/dev/null || true)
        fi

        if [ -z "$RESOLVED_VERSION" ]; then
            echo -e "${RED}Failed to resolve a release tag from GitHub.${NC}"
            echo -e "${RED}Retry with an explicit version: $0 -v v0.3.35${NC}"
            exit 1
        fi

        echo -e "${GREEN}Resolved latest version: ${RESOLVED_VERSION}${NC}"
    else
        RESOLVED_VERSION="$TARGET_VERSION"
    fi

    FILENAME="zshellcheck_${GOOS}_${GOARCH}.tar.gz"
    URL="https://github.com/afadesigns/zshellcheck/releases/download/${RESOLVED_VERSION}/${FILENAME}"
    CHECKSUM_URL="https://github.com/afadesigns/zshellcheck/releases/download/${RESOLVED_VERSION}/checksums.txt"

    echo -e "Downloading version ${BLUE}${RESOLVED_VERSION}${NC}..."
    
    # Download to TMP_DIR
    pushd "$TMP_DIR" > /dev/null

    if ! command -v curl &> /dev/null; then
        echo -e "${RED}Error: curl is required.${NC}"; exit 1
    fi
    if ! command -v tar &> /dev/null; then
        echo -e "${RED}Error: tar is required.${NC}"; exit 1
    fi

    # Download Checksums
    if curl -sL -o "checksums.txt" "$CHECKSUM_URL"; then
        HAS_CHECKSUMS=true
    else 
        echo -e "${YELLOW}Warning: Could not download checksums.txt. Skipping verification.${NC}"
        HAS_CHECKSUMS=false
    fi

    # Download Binary
    if curl -sL -o "$FILENAME" "$URL"; then
        # Verify — match the exact filename at end-of-line so sibling
        # entries (e.g. <archive>.sbom.json) are not selected by substring.
        if [ "$HAS_CHECKSUMS" = true ]; then
            local_sum_line=$(awk -v f="$FILENAME" '$2 == f {print; exit}' checksums.txt)
            if [ -z "$local_sum_line" ]; then
                echo -e "${YELLOW}No checksum entry for $FILENAME in checksums.txt. Skipping verification.${NC}"
            elif command -v sha256sum &> /dev/null; then
                if printf '%s\n' "$local_sum_line" | sha256sum -c - --status; then
                    echo -e "${GREEN}Checksum verified.${NC}"
                else
                    echo -e "${RED}Checksum verification failed!${NC}"; exit 1
                fi
            elif command -v shasum &> /dev/null; then
                if printf '%s\n' "$local_sum_line" | shasum -a 256 -c - --status; then
                    echo -e "${GREEN}Checksum verified.${NC}"
                else
                    echo -e "${RED}Checksum verification failed!${NC}"; exit 1
                fi
            else
                echo -e "${YELLOW}sha256sum not found, skipping verification.${NC}"
            fi
        fi

        tar -xzf "$FILENAME" zshellcheck
        # Extract only the documented support files. Older archives may
        # contain only the executable.
        for member in man/man1/zshellcheck.1 completions/zsh/_zshellcheck \
            completions/bash/zshellcheck-completion.bash; do
            if tar -tzf "$FILENAME" "$member" > /dev/null 2>&1; then
                tar -xzf "$FILENAME" "$member"
            fi
        done
        BUILD_SUCCESS=true
    else
        echo -e "${RED}Download failed.${NC}"
        exit 1
    fi
    
    popd > /dev/null
fi

# --- INSTALLATION ---

# Determine install locations
if [ "$EUID" -eq 0 ]; then
    BIN_DIR="/usr/local/bin"
    MAN_DIR="/usr/local/share/man/man1"
    ZSH_COMP_DIR="/usr/local/share/zsh/site-functions"
    BASH_COMP_DIR="/usr/local/share/bash-completion/completions"
else
    BIN_DIR="$HOME/.local/bin"
    MAN_DIR="$HOME/.local/share/man/man1"
    ZSH_COMP_DIR="$HOME/.local/share/zsh/site-functions"
    BASH_COMP_DIR="$HOME/.local/share/bash-completion/completions"
fi

# Source of files depends on build method
if [ -n "$TMP_DIR" ]; then
    SOURCE_BIN="$TMP_DIR/zshellcheck"
    SOURCE_MAN="$TMP_DIR/man/man1/zshellcheck.1"
    SOURCE_ZSH_COMP="$TMP_DIR/completions/zsh/_zshellcheck"
    SOURCE_BASH_COMP="$TMP_DIR/completions/bash/zshellcheck-completion.bash"
else
    SOURCE_BIN="zshellcheck"
    SOURCE_MAN="man/man1/zshellcheck.1"
    SOURCE_ZSH_COMP="completions/zsh/_zshellcheck"
    SOURCE_BASH_COMP="completions/bash/zshellcheck-completion.bash"
fi

echo -e "Installing binary to ${BLUE}$BIN_DIR${NC}..."
mkdir -p "$BIN_DIR"
if mv "$SOURCE_BIN" "$BIN_DIR/zshellcheck"; then
    echo -e "${GREEN}✓ Binary installed.${NC}"
else
    echo -e "${RED}Failed to move binary.${NC}"
    if [ -t 0 ] || [ "$YES_TO_ALL" = true ] && command -v sudo &> /dev/null; then
        echo -e "${YELLOW}Attempting to install with sudo...${NC}"
        if sudo mv "$SOURCE_BIN" "$BIN_DIR/zshellcheck"; then
             echo -e "${GREEN}✓ Binary installed with sudo.${NC}"
        else
             echo -e "${RED}Failed to install binary even with sudo.${NC}"
             exit 1
        fi
    else
        exit 1
    fi
fi

# Install Man Page
if [ -n "$SOURCE_MAN" ] && [ -f "$SOURCE_MAN" ]; then
    echo -e "Installing man page to ${BLUE}$MAN_DIR${NC}..."
    mkdir -p "$MAN_DIR"
    cp "$SOURCE_MAN" "$MAN_DIR/zshellcheck.1"
    echo -e "${GREEN}✓ Man page installed.${NC}"
fi

# Install Zsh Completion
if [ -n "$SOURCE_ZSH_COMP" ] && [ -f "$SOURCE_ZSH_COMP" ]; then
    echo -e "Installing Zsh completions to ${BLUE}$ZSH_COMP_DIR${NC}..."
    mkdir -p "$ZSH_COMP_DIR"
    cp "$SOURCE_ZSH_COMP" "$ZSH_COMP_DIR/_zshellcheck"
    echo -e "${GREEN}✓ Zsh completions installed.${NC}"
fi

# Install Bash Completion
if [ -n "$SOURCE_BASH_COMP" ] && [ -f "$SOURCE_BASH_COMP" ]; then
    echo -e "Installing Bash completions to ${BLUE}$BASH_COMP_DIR${NC}..."
    mkdir -p "$BASH_COMP_DIR"
    cp "$SOURCE_BASH_COMP" "$BASH_COMP_DIR/zshellcheck"
    echo -e "${GREEN}✓ Bash completions installed.${NC}"
fi

# --- CONFIGURATION ---

echo ""
echo -e "${GREEN}Installation complete!${NC}"

SHELL_CONFIG=$(detect_shell_config)

# Path check
if [[ ":$PATH:" != *":${BIN_DIR}:"* ]]; then
    echo ""
    echo -e "${YELLOW}WARNING: $BIN_DIR is not in your PATH.${NC}"
    EXPORT_CMD="export PATH=\"
$PATH:$BIN_DIR\""
    
    if [ -n "$SHELL_CONFIG" ]; then
        if line_exists "$EXPORT_CMD" "$SHELL_CONFIG"; then
             echo -e "${GREEN}✓ PATH export already exists in $SHELL_CONFIG.${NC}"
        elif ask_yes_no "Would you like to append the PATH export to $SHELL_CONFIG?"; then
            echo "" >> "$SHELL_CONFIG"
            echo "# Added by zshellcheck installer" >> "$SHELL_CONFIG"
            echo "$EXPORT_CMD" >> "$SHELL_CONFIG"
            echo -e "${GREEN}✓ Added to $SHELL_CONFIG.${NC} Please restart your shell or run 'source $SHELL_CONFIG'."
        else
            echo "Please add this to your config:"
            echo -e "  ${BLUE}$EXPORT_CMD${NC}"
        fi
    else
        echo "Please add this to your config:"
        echo -e "  ${BLUE}$EXPORT_CMD${NC}"
    fi
fi

# Fpath check
if [ "$EUID" -ne 0 ] && [[ "$SHELL" == *"zsh"* ]]; then
    FPATH_CMD="fpath+=($ZSH_COMP_DIR)"
    
    echo ""
    echo -e "${BLUE}Zsh Completions:${NC}"
    if [ -n "$SHELL_CONFIG" ]; then
         if line_exists "$FPATH_CMD" "$SHELL_CONFIG"; then
            echo -e "${GREEN}✓ fpath update already exists in $SHELL_CONFIG.${NC}"
         elif ask_yes_no "Would you like to add the completion directory to your fpath in $SHELL_CONFIG?"; then
            echo "" >> "$SHELL_CONFIG"
            echo "# Added by zshellcheck installer" >> "$SHELL_CONFIG"
            echo "$FPATH_CMD" >> "$SHELL_CONFIG"
            echo -e "${GREEN}✓ Added to $SHELL_CONFIG.${NC}"
            echo -e "${YELLOW}Note: Ensure this line appears BEFORE 'autoload -Uz compinit && compinit'.${NC}"
        else
            echo "Add this to ~/.zshrc before 'compinit':"
            echo -e "  ${BLUE}$FPATH_CMD${NC}"
        fi
    else
        echo "Add this to ~/.zshrc before 'compinit':"
        echo -e "  ${BLUE}$FPATH_CMD${NC}"
    fi
fi

echo ""
echo "Run 'zshellcheck --help' to get started."
