# No data gives an empty config: the typed render's empty terraform_data type is left out, because
# OpenTofu rejects an empty resource block.
{
  demo.items = { };
}
