package testfixture

const UpdateRecipes = `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2,relate_recipe=$3,chunk_recipe=$4,embed_recipe=$5,dense_recipe=$6,lexical_recipe=$7,retrieval_recipe=$8 WHERE singleton`
