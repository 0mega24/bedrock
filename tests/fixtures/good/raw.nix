# The raw layer next to a typed object: a resource, a data source and an import.
{
  demo = {
    items.a.value = "one";
    resources.terraform_data.raw.input = "plain";
    data.terraform_remote_state.state = {
      backend = "local";
      config.path = "state.tfstate";
    };
    imports = [
      {
        to = "terraform_data.a";
        id = "a";
      }
    ];
  };
}
