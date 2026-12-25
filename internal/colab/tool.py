"""Google's own Colab tool, asked for less: without this its sign-in also wants
Google Cloud and Drive. Run by colab.go."""
import colab_cli.auth
import colab_cli.auto_update

colab_cli.auth.PUBLIC_SCOPES = [
    "openid",
    "https://www.googleapis.com/auth/userinfo.email",
    "https://www.googleapis.com/auth/colaboratory",
]
colab_cli.auto_update.run_background_check = lambda: None

from colab_cli.cli import main  # noqa: E402

main()
