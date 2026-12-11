# No data, and empty raw blocks, give an empty config: OpenTofu rejects an empty resource block.
{
  demo = {
    resources.terraform_data.nothing = { };
    data.terraform_remote_state.nothing = { };
  };
}
